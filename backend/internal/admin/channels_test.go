package admin

import "testing"

func TestChannelChecks(t *testing.T) {
	if f := checkEmail(emailSettings{Enabled: true, Port: 587}, false); f["host"] == "" || f["from"] == "" || f["password"] == "" {
		t.Fatalf("enabled email needs host, from and password: %v", f)
	}
	if f := checkEmail(emailSettings{Enabled: true, Host: "smtp.example.test", Port: 587, From: "billing@example.test"}, true); len(f) != 0 {
		t.Fatalf("saved password is enough: %v", f)
	}
	if f := checkEmail(emailSettings{From: "not-an-address"}, false); f["from"] == "" {
		t.Fatal("bad from address")
	}
	if f := checkSMS(smsSettings{Enabled: true, APIURL: "http://sms.example.test"}, false); f["apiUrl"] == "" || f["apiKey"] == "" {
		t.Fatalf("sms needs https and a key: %v", f)
	}
	if f := checkSMS(smsSettings{Enabled: true, Provider: "Example", Sender: "SPJGRP", APIURL: "https://sms.example.test/send"}, true); len(f) != 0 {
		t.Fatalf("saved sms key is enough: %v", f)
	}
	if f := checkWhatsApp(whatsappSettings{Enabled: true, Provider: "Example", PhoneNumberID: "123", APIURL: "https://graph.example.test"}, false); f["token"] == "" {
		t.Fatalf("whatsapp needs a token: %v", f)
	}
	pub := publicChannels(storedChannels{emailSealed: []byte("sealed"), smsSealed: []byte("sealed"), whatsappSealed: []byte("sealed")})
	if pub.Email.Password != "" || pub.SMS.APIKey != "" || pub.WhatsApp.Token != "" {
		t.Fatal("public settings must not carry secrets")
	}
	if !pub.Email.PasswordSet || !pub.SMS.APIKeySet || !pub.WhatsApp.TokenSet {
		t.Fatal("public settings must say a secret is saved")
	}
}
