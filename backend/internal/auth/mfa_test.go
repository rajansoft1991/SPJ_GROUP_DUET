package auth

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"spjerp/internal/config"
)

func TestTOTPMatchesRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	cases := []struct {
		unix int64
		code string
	}{
		{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"},
		{1234567890, "005924"}, {2000000000, "279037"},
	}
	for _, c := range cases {
		if got := totpCode(secret, totpStep(time.Unix(c.unix, 0))); got != c.code {
			t.Errorf("t=%d: got %s, want %s", c.unix, got, c.code)
		}
	}
}

func TestMatchTOTPWindow(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111111, 0)
	step := totpStep(now)
	if got := matchTOTP(secret, totpCode(secret, step), now); got != step {
		t.Fatalf("current code: step %d, want %d", got, step)
	}
	if got := matchTOTP(secret, totpCode(secret, step-1), now); got != step-1 {
		t.Fatalf("previous code should still work, got %d", got)
	}
	if got := matchTOTP(secret, totpCode(secret, step+1), now); got != step+1 {
		t.Fatalf("next code should work, got %d", got)
	}
	if got := matchTOTP(secret, totpCode(secret, step-2), now); got != -1 {
		t.Fatalf("a code two steps old must fail, got %d", got)
	}
	spaced := totpCode(secret, step)
	spaced = spaced[:3] + " " + spaced[3:]
	if got := matchTOTP(secret, spaced, now); got != step {
		t.Fatalf("spaces should be ignored, got %d", got)
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if matchTOTP(secret, bad, now) != -1 {
			t.Errorf("%q should not match", bad)
		}
	}
}

func TestOtpauthURL(t *testing.T) {
	u := otpauthURL([]byte("12345678901234567890"), "priya@spj.local")
	for _, want := range []string{"otpauth://totp/SPJ_GROUP_DUET:priya@spj.local?", "secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
		"issuer=SPJ_GROUP_DUET", "digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("%s missing %q", u, want)
		}
	}
	if g := groupSecret([]byte("12345678901234567890")); g != "GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ" {
		t.Errorf("grouped secret %q", g)
	}
}

func TestSealSecretRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	s := &Service{cfg: config.Config{MFAKey: key}}
	plain := []byte("12345678901234567890")
	sealed, err := s.sealSecret(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, plain) {
		t.Fatal("secret stored in clear")
	}
	got, err := s.openSecret(sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: %v %q", err, got)
	}
	other := &Service{cfg: config.Config{MFAKey: bytes.Repeat([]byte{8}, 32)}}
	if _, err := other.openSecret(sealed); err == nil {
		t.Fatal("a different key must not open the secret")
	}
	channel, err := s.SealChannelSecret(plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.openSecret(channel); err == nil {
		t.Fatal("a channel secret must not open as an MFA secret")
	}
	gotChannel, err := s.OpenChannelSecret(channel)
	if err != nil || !bytes.Equal(gotChannel, plain) {
		t.Fatalf("channel open: %v %q", err, gotChannel)
	}
}

func TestRecoveryCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		c, err := newRecoveryCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != 11 || c[5] != '-' {
			t.Fatalf("code %q has the wrong shape", c)
		}
		if strings.ContainsAny(c, "01ilo") {
			t.Fatalf("code %q has a confusing letter", c)
		}
		seen[c] = true
	}
	if len(seen) < 50 {
		t.Fatal("recovery codes repeat")
	}
	if normaliseRecovery(" ABCDE-FGHJK ") != "abcdefghjk" {
		t.Fatal("recovery codes should ignore case, spaces and dashes")
	}
}
