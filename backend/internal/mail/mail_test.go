package mail

import (
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestNewSMTPConfigured(t *testing.T) {
	if NewSMTP("", 587, "", "", "").Configured() {
		t.Fatal("empty host must not count as configured")
	}
	if !NewSMTP("smtp.example.test", 587, "u", "p", "billing@example.test").Configured() {
		t.Fatal("saved host must count as configured")
	}
}

func TestParseList(t *testing.T) {
	got, err := ParseList("a@x.in; Bill <b@y.co.in>, ")
	if err != nil || len(got) != 2 || got[1] != "b@y.co.in" {
		t.Fatalf("ParseList = %v, %v", got, err)
	}
	if _, err := ParseList("not-an-address"); err == nil {
		t.Fatal("bad address accepted")
	}
}

func TestBuild(t *testing.T) {
	from := &mail.Address{Name: "SPJ", Address: "erp@spj.in"}
	msg := string(Build(from, Message{To: []string{"a@x.in"}, Cc: []string{"c@x.in"}, Subject: "Invoice ₹",
		Body: "Hello\nThere", Attachments: []Attachment{{Name: "invoice-1.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.3")}}}, time.Now()))
	for _, want := range []string{"To: a@x.in\r\n", "Cc: c@x.in\r\n", "multipart/mixed", `filename="invoice-1.pdf"`, "=?utf-8?q?"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q", want)
		}
	}
}
