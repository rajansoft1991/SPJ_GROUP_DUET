// Package mail sends emails with attachments through the SMTP server set in the environment
// (SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASSWORD, MAIL_FROM). Port 465 uses TLS from the start;
// other ports upgrade with STARTTLS when the server offers it.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"spjerp/internal/config"
)

// ErrDeliveryUnknown means DATA ended without a definitive SMTP reply.
var ErrDeliveryUnknown = errors.New("mail: could not confirm acceptance")

// ErrNotConfigured is returned when the server has no SMTP account.
var ErrNotConfigured = errors.New("mail: SMTP is not configured")

type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

type Message struct {
	To, Cc      []string
	ReplyTo     string
	Subject     string
	Body        string // plain text
	Attachments []Attachment
}

type Sender interface {
	Configured() bool
	Send(ctx context.Context, m Message) error
}

func New(cfg config.Config) Sender { return smtpSender{cfg: cfg} }

// NewSMTP builds a sender from one company's saved SMTP account.
func NewSMTP(host string, port int, user, password, from string) Sender {
	return smtpSender{cfg: config.Config{
		SMTP:     config.SMTP{Host: host, Port: port, User: user, Password: password},
		MailFrom: from,
	}}
}

type smtpSender struct{ cfg config.Config }

func (s smtpSender) Configured() bool { return s.cfg.SMTP.Host != "" }

// ParseList splits "a@x.in, b@y.in" (commas or semicolons) into clean addresses.
func ParseList(s string) ([]string, error) {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		a, err := mail.ParseAddress(part)
		if err != nil || !strings.Contains(a.Address, ".") || strings.ContainsAny(a.Address, "\r\n") {
			return nil, fmt.Errorf("%q is not an email address", part)
		}
		out = append(out, a.Address)
	}
	return out, nil
}

func header(k, v string) string { return k + ": " + v + "\r\n" }

// Build writes the MIME message; it is exported for tests.
func Build(from *mail.Address, m Message, now time.Time) []byte {
	var b bytes.Buffer
	b.WriteString(header("From", from.String()))
	b.WriteString(header("To", strings.Join(m.To, ", ")))
	if len(m.Cc) > 0 {
		b.WriteString(header("Cc", strings.Join(m.Cc, ", ")))
	}
	if m.ReplyTo != "" {
		b.WriteString(header("Reply-To", m.ReplyTo))
	}
	b.WriteString(header("Subject", mime.QEncoding.Encode("utf-8", m.Subject)))
	b.WriteString(header("Date", now.Format(time.RFC1123Z)))
	b.WriteString(header("MIME-Version", "1.0"))
	body := base64Lines([]byte(strings.ReplaceAll(m.Body, "\n", "\r\n")))
	if len(m.Attachments) == 0 {
		b.WriteString(header("Content-Type", "text/plain; charset=UTF-8"))
		b.WriteString(header("Content-Transfer-Encoding", "base64"))
		b.WriteString("\r\n" + body)
		return b.Bytes()
	}
	var rnd [12]byte
	_, _ = rand.Read(rnd[:])
	boundary := "spj-" + hex.EncodeToString(rnd[:])
	b.WriteString(header("Content-Type", `multipart/mixed; boundary="`+boundary+`"`))
	b.WriteString("\r\n--" + boundary + "\r\n")
	b.WriteString(header("Content-Type", "text/plain; charset=UTF-8"))
	b.WriteString(header("Content-Transfer-Encoding", "base64"))
	b.WriteString("\r\n" + body)
	for _, a := range m.Attachments {
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		name := mime.QEncoding.Encode("utf-8", a.Name)
		b.WriteString("\r\n--" + boundary + "\r\n")
		b.WriteString(header("Content-Type", ct+`; name="`+name+`"`))
		b.WriteString(header("Content-Disposition", `attachment; filename="`+name+`"`))
		b.WriteString(header("Content-Transfer-Encoding", "base64"))
		b.WriteString("\r\n" + base64Lines(a.Data))
	}
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.Bytes()
}

func base64Lines(data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.String()
}

func (s smtpSender) Send(ctx context.Context, m Message) error {
	if !s.Configured() {
		return ErrNotConfigured
	}
	from, err := mail.ParseAddress(s.cfg.MailFrom)
	if err != nil {
		return fmt.Errorf("MAIL_FROM: %w", err)
	}
	if len(m.To) == 0 {
		return errors.New("mail: no recipient")
	}
	msg := Build(from, m, time.Now())
	host := s.cfg.SMTP.Host
	addr := net.JoinHostPort(host, fmt.Sprint(s.cfg.SMTP.Port))

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(30 * time.Second)
	}
	dialer := &net.Dialer{Deadline: deadline}
	var conn net.Conn
	if s.cfg.SMTP.Port == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: host})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.cfg.SMTP.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return err
			}
		}
	}
	if s.cfg.SMTP.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.SMTP.User, s.cfg.SMTP.Password, host)); err != nil {
			return err
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	for _, to := range append(append([]string{}, m.To...), m.Cc...) {
		if err := c.Rcpt(to); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		var reply *textproto.Error
		if errors.As(err, &reply) {
			return err
		}
		return ErrDeliveryUnknown
	}
	// The server already accepted DATA. A broken QUIT must not cause another send.
	_ = c.Quit()
	return nil
}
