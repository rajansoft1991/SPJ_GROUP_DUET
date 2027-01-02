package admin

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/config"
)

func TestChannelSettingsKeepSecretsSealed(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	org := newOrg(t, ctx, tx)
	user := uuid.New()
	exec(t, ctx, tx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Channel admin', 'x')`,
		user, "channel-"+user.String()+"@example.test")

	svc := auth.NewService(pool, config.Config{MFAKey: bytes.Repeat([]byte{9}, 32)}, nil)
	sealed, err := svc.SealChannelSecret([]byte("smtp-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("smtp-secret")) {
		t.Fatal("secret stored in clear")
	}

	if err := saveChannels(ctx, tx, org.a, user, storedChannels{
		email:       emailSettings{Enabled: true, Host: "smtp.example.test", Port: 587, User: "billing", From: "billing@example.test"},
		emailSealed: sealed,
		sms:         smsSettings{Provider: "Example", Sender: "SPJGRP", APIURL: "https://sms.example.test/send"},
		whatsapp:    whatsappSettings{Provider: "Example", PhoneNumberID: "1099", APIURL: "https://graph.example.test"},
	}); err != nil {
		t.Fatal(err)
	}

	st, err := loadChannels(ctx, tx, org.a)
	if err != nil {
		t.Fatal(err)
	}
	if st.email.Host != "smtp.example.test" || !st.email.Enabled {
		t.Fatalf("saved email: %+v", st.email)
	}
	got, err := svc.OpenChannelSecret(st.emailSealed)
	if err != nil || string(got) != "smtp-secret" {
		t.Fatalf("open: %v %q", err, got)
	}
	pub := publicChannels(st)
	if pub.Email.Password != "" || !pub.Email.PasswordSet {
		t.Fatalf("public email leaked or lost the set flag: %+v", pub.Email)
	}
}

func TestChannelSaveKeepsTheOtherChannel(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	org := newOrg(t, ctx, tx)
	user := uuid.New()
	exec(t, ctx, tx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Channel admin', 'x')`,
		user, "channel-"+user.String()+"@example.test")
	if _, err := tx.Exec(ctx, `INSERT INTO company_channel_settings (company_id) VALUES ($1)`, org.a); err != nil {
		t.Fatal(err)
	}
	emailSeal := []byte("email-sealed")
	smsSeal := []byte("sms-sealed")
	if err := saveChannelKind(ctx, tx, org.a, user, "email", storedChannels{
		email: emailSettings{Enabled: true, Host: "smtp.example.test", Port: 587, User: "billing", From: "billing@example.test"}, emailSealed: emailSeal,
	}); err != nil {
		t.Fatal(err)
	}
	if err := saveChannelKind(ctx, tx, org.a, user, "sms", storedChannels{
		sms: smsSettings{Enabled: true, Provider: "Example", Sender: "SPJGRP", APIURL: "https://sms.example.test/send"}, smsSealed: smsSeal,
	}); err != nil {
		t.Fatal(err)
	}
	st, err := loadChannels(ctx, tx, org.a)
	if err != nil {
		t.Fatal(err)
	}
	if st.email.Host != "smtp.example.test" || string(st.emailSealed) != "email-sealed" {
		t.Fatalf("sms save overwrote email: %+v", st.email)
	}
	if st.sms.APIURL != "https://sms.example.test/send" || string(st.smsSealed) != "sms-sealed" {
		t.Fatalf("sms was not saved: %+v", st.sms)
	}
}
