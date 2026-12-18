package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"spjerp/internal/config"
)

// Mailer sends plain-text emails.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

func NewMailer(cfg config.Config) Mailer {
	if cfg.SMTP.Host == "" {
		return logMailer{dev: cfg.IsDev()}
	}
	return smtpMailer{cfg: cfg}
}

// logMailer writes emails to the log; in development the body (with any link) is included.
type logMailer struct{ dev bool }

func (logMailer) DeliveryDisabled() bool { return true }

func (m logMailer) Send(_ context.Context, to, subject, body string) error {
	if m.dev {
		slog.Info("email (SMTP not configured, not sent)", "to", to, "subject", subject, "body", "\n"+body)
	} else {
		slog.Warn("email dropped: SMTP not configured", "to", to, "subject", subject)
	}
	return nil
}

type smtpMailer struct{ cfg config.Config }

func (m smtpMailer) Send(_ context.Context, to, subject, body string) error {
	from, err := mail.ParseAddress(m.cfg.MailFrom)
	if err != nil {
		return fmt.Errorf("MAIL_FROM: %w", err)
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from.String(), to, subject, time.Now().Format(time.RFC1123Z))
	msg.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	msg.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))

	var a smtp.Auth
	if m.cfg.SMTP.User != "" {
		a = smtp.PlainAuth("", m.cfg.SMTP.User, m.cfg.SMTP.Password, m.cfg.SMTP.Host)
	}
	addr := fmt.Sprintf("%s:%d", m.cfg.SMTP.Host, m.cfg.SMTP.Port)
	return smtp.SendMail(addr, a, from.Address, []string{to}, []byte(msg.String()))
}

// sendAsync sends without making the caller wait, so timing never reveals whether an email went out.
func (s *Service) sendAsync(to, subject, body string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.mail.Send(ctx, to, subject, body); err != nil {
			slog.Error("send email", "err", err, "subject", subject)
		}
	}()
}
