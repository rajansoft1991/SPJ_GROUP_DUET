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
		emailSettings:    emailSettings{Enabled: true, Host: "smtp.example.test", Port: 587, User: "billing", From: "billing@example.test"},
		emailSealed:      sealed,
		smsSettings:      smsSettings{Provider: "Example", Sender: "SPJGRP", APIURL: "https://sms.example.test/send"},
		whatsappSettings: whatsappSettings{Provider: "Example", PhoneNumberID: "1099", APIURL: "https://graph.example.test"},
	}); err != nil {
		t.Fatal(err)
	}

	st, err := loadChannels(ctx, tx, org.a)
	if err != nil {
		t.Fatal(err)
	}
	if st.Host != "smtp.example.test" || !st.emailSettings.Enabled {
		t.Fatalf("saved email: %+v", st.emailSettings)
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
