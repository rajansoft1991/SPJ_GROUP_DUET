package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/readiness"
)

// No database round trip. Include the cumulative empty-acquire count
// so an operator can see contention even after a connection becomes free.
func observePool(ctx context.Context, pool *pgxpool.Pool, ready *readiness.Monitor) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		s := pool.Stat()
		slog.Info("pool", "busy", s.AcquiredConns(), "max", s.MaxConns(),
			"waits", s.EmptyAcquireCount(), "ready", ready.Current().Ready)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Only exact API records and typed backup markers are eligible. Never copy a raw line,
// free text, arbitrary JSON keys, error detail or a user-supplied identifier.
const prefix = `^time=([^ ]+) level=INFO msg=`

var (
	// A tool diagnostic may precede the marker without a newline in older logs.
	// Match only the fixed UTC marker at the end and discard the entire prefix.
	backupRecord = regexp.MustCompile(`time=([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z) level=ERROR msg=backup_failed source=(scheduled|manual) stage=(directory|dump|ownership|publish|retention)$`)
	// Accept older access logs too. Neither the method nor the route enters the bundle.
	httpRecord = regexp.MustCompile(prefix + `http area=(signin|backup|readiness|other) status=([1-5][0-9]{2}) ms=([0-9]{1,12}) request_id=([A-Z2-7]{26})` +
		`(?: method=(?:GET|HEAD|POST|PUT|PATCH|DELETE|CONNECT|OPTIONS|TRACE|OTHER) path=(?:unmatched|/[a-zA-Z0-9_./{}*-]*))?$`)
	poolRecord = regexp.MustCompile(prefix + `pool busy=([0-9]{1,9}) max=([1-9][0-9]{0,8}) waits=([0-9]{1,18}) ready=(true|false)$`)
)

type supportEvent struct {
	Source string        `json:"source,omitempty"`
	Stage  string        `json:"stage,omitempty"`
	Time   time.Time     `json:"time"`
	Kind   string        `json:"kind"`
	ID     string        `json:"request_id,omitempty"`
	Status int           `json:"status,omitempty"`
	MS     int64         `json:"ms,omitempty"`
	Pool   *poolSnapshot `json:"pool,omitempty"`
}

type poolSnapshot struct {
	Busy  int   `json:"busy"`
	Max   int   `json:"max"`
	Waits int64 `json:"waits"`
	Ready bool  `json:"ready"`
}

// Older Compose jobs wrote date(1) output without a source. Accept only the
// two known zones and exact format. Never forward free-form shell output.
func legacyDumpTime(line string) (time.Time, bool) {
	// stderr from pg_dump may end without a newline. Only the final fixed-width
	// marker is eligible, even when the diagnostic itself contains marker text.
	const marker = "backup FAILED at "
	i := strings.LastIndex(line, marker)
	if i < 0 || len(line)-i != len(marker)+len(time.UnixDate) {
		return time.Time{}, false
	}
	raw := line[i+len(marker):]
	zone := time.UTC
	if strings.Contains(raw, " IST ") {
		zone = time.FixedZone("IST", 19800)
	}
	at, err := time.ParseInLocation(time.UnixDate, raw, zone)
	return at, err == nil && at.Location() == zone && at.Format(time.UnixDate) == raw
}

func supportBundle(in io.Reader, out, receiver io.Writer) error {
	bundle, alerts := json.NewEncoder(out), json.NewEncoder(receiver)
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	seen := false
	for sc.Scan() {
		line := sc.Text()
		var e supportEvent
		var stamp string
		var kinds []string
		if m := backupRecord.FindStringSubmatch(line); m != nil {
			stamp, e.Source, e.Stage = m[1], m[2], m[3]
			kinds = append(kinds, "backup_failed")
		} else if at, ok := legacyDumpTime(line); ok {
			stamp, e.Source, e.Stage = at.UTC().Format(time.RFC3339), "legacy", "dump"
			kinds = append(kinds, "backup_failed")
		} else if m := httpRecord.FindStringSubmatch(line); m != nil {
			stamp, e.ID = m[1], m[5]
			e.Status, _ = strconv.Atoi(m[3])
			e.MS, _ = strconv.ParseInt(m[4], 10, 64)
			if m[2] == "signin" && e.Status >= 400 {
				kinds = append(kinds, "signin_failed")
			}
			if e.Status == 401 || e.Status == 403 {
				kinds = append(kinds, "access_denied")
			}
			if e.Status >= 500 {
				kinds = append(kinds, "app_error")
				switch m[2] {
				case "backup":
					// A 503 can come from the readiness or restore gate before a handler runs.
					if e.Status == 500 {
						kinds = append(kinds, "backup_failed")
					}
				case "readiness":
					kinds = append(kinds, "not_ready")
				}
			}
			if e.MS >= 1000 {
				kinds = append(kinds, "slow")
			}
		} else if m := poolRecord.FindStringSubmatch(line); m != nil {
			stamp = m[1]
			p := &poolSnapshot{Ready: m[5] == "true"}
			p.Busy, _ = strconv.Atoi(m[2])
			p.Max, _ = strconv.Atoi(m[3])
			p.Waits, _ = strconv.ParseInt(m[4], 10, 64)
			if p.Busy > p.Max {
				continue
			}
			e.Pool = p
			kinds = append(kinds, "pool")
			if !p.Ready {
				kinds = append(kinds, "not_ready")
			}
			if p.Busy == p.Max {
				kinds = append(kinds, "pool_full")
			}
		} else {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			continue
		}
		seen = true
		e.Time = at.UTC()
		for _, kind := range kinds {
			e.Kind = kind
			if err := bundle.Encode(e); err != nil {
				return err
			}
			switch kind {
			case "app_error", "backup_failed", "not_ready", "pool_full":
				if err := alerts.Encode(e); err != nil {
					return err
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if !seen {
		return errors.New("no recognized API records")
	}
	return nil
}
