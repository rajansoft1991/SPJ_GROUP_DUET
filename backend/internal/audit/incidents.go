package audit

// B05 F27 (docs/F27_AUDIT.md): security incidents that the audit trail opened, and audit entries
// that could not be written, are mailed to the active super admins. One server sends each
// incident once (rows are taken with SKIP LOCKED); the restriction itself is in the incident row.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
)

// Sender sends one mail (auth.Mailer).
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Notifier mails new security incidents and missed audit entries to the people Admins names
// (the active super admins).
type Notifier struct {
	Pool         *pgxpool.Pool
	Mail         Sender
	Admins       func(context.Context) ([]string, error)
	seenFailures int64
}

var incidentWords = map[string]string{
	"account_locked":      "Account locked for 15 minutes after five failed sign-in attempts",
	"token_reuse":         "A sign-in token was used again (possible theft); that session was ended",
	"mfa_emergency_reset": "Two-step sign-in was reset from the server console",
	"privilege_change":    "Access rights were changed",
	"export_burst":        "Many exports or downloads in ten minutes; that user's exports are paused for 15 minutes",
}

var istZone = time.FixedZone("IST", 5*3600+1800)

// Run sends alerts every interval until ctx ends.
func (n *Notifier) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := n.Once(ctx); err != nil {
			slog.Error("security incident alert not sent", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once mails what is new: missed audit entries since the last check, then unsent incidents.
func (n *Notifier) Once(ctx context.Context) error {
	if f := Failures(); f > n.seenFailures {
		to, err := n.recipients(ctx)
		if err != nil {
			return fmt.Errorf("audit entries not recorded (%d) and no admin list: %w", f-n.seenFailures, err)
		}
		body := fmt.Sprintf("%d audit entries could not be written since the last check (%s). Sensitive actions are refused "+
			"until the audit trail works again. The entries are kept in the audit spool; run api -audit-reconcile on the server "+
			"once the database accepts them.", f-n.seenFailures, time.Now().In(istZone).Format("02 Jan 2006 3:04 PM IST"))
		for _, a := range to {
			if err := n.Mail.Send(ctx, a, "SPJ GROUP ERP security alert: audit trail not recording", body); err != nil {
				return err
			}
		}
		n.seenFailures = f
	}
	return db.WithTx(ctx, n.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT s.id, s.kind, s.at, COALESCE(u.email, ''), s.restricted_until
			  FROM security_incidents s LEFT JOIN users u ON u.id = s.user_id
			 WHERE s.notified_at IS NULL ORDER BY s.id LIMIT 50 FOR UPDATE OF s SKIP LOCKED`)
		if err != nil {
			return err
		}
		type inc struct {
			id    int64
			kind  string
			at    time.Time
			email string
			until *time.Time
		}
		var list []inc
		for rows.Next() {
			var i inc
			if err := rows.Scan(&i.id, &i.kind, &i.at, &i.email, &i.until); err != nil {
				return err
			}
			list = append(list, i)
		}
		if err := rows.Err(); err != nil || len(list) == 0 {
			return err
		}
		to, err := n.recipients(ctx)
		if err != nil {
			return err
		}
		var b strings.Builder
		ids := []int64{}
		for _, i := range list {
			w := incidentWords[i.kind]
			if w == "" {
				w = i.kind
			}
			who := i.email
			if who == "" {
				who = "unknown user"
			}
			fmt.Fprintf(&b, "- %s: %s (%s)\n", i.at.In(istZone).Format("02 Jan 2006 3:04 PM IST"), w, who)
			ids = append(ids, i.id)
		}
		b.WriteString("\nDetails are in the audit log. Restrictions are temporary and end by themselves.\n")
		for _, a := range to {
			if err := n.Mail.Send(ctx, a, fmt.Sprintf("SPJ GROUP ERP security alert: %d new", len(list)), b.String()); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET notified_at = now() WHERE id = ANY($1)`, ids)
		return err
	})
}

func (n *Notifier) recipients(ctx context.Context) ([]string, error) {
	disabled, ok := n.Mail.(interface{ DeliveryDisabled() bool })
	if n.Mail == nil || n.Admins == nil || (ok && disabled.DeliveryDisabled()) {
		return nil, fmt.Errorf("security alert delivery unavailable")
	}
	to, err := n.Admins(ctx)
	if err != nil {
		return nil, err
	}
	if len(to) == 0 {
		return nil, fmt.Errorf("security alert has no recipients")
	}
	for _, addr := range to {
		if strings.TrimSpace(addr) == "" {
			return nil, fmt.Errorf("blank security alert address")
		}
	}
	return to, nil
}
