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

// Only two complete slog text records are eligible. Never copy a raw line,
// free text, arbitrary JSON keys, error detail or a user-supplied identifier.
const prefix = `^time=([^ ]+) level=INFO msg=`

var (
	httpRecord = regexp.MustCompile(prefix + `http area=(signin|backup|readiness|other) status=([1-5][0-9]{2}) ms=([0-9]{1,12}) request_id=([A-Z2-7]{26})$`)
	poolRecord = regexp.MustCompile(prefix + `pool busy=([0-9]{1,9}) max=([1-9][0-9]{0,8}) waits=([0-9]{1,18}) ready=(true|false)$`)
)

type supportEvent struct {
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
		if m := httpRecord.FindStringSubmatch(line); m != nil {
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
					kinds = append(kinds, "backup_failed")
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
