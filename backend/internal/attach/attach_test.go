package attach

import "testing"

func TestKind(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0x00}
	if kind, msg := Kind("photo.jpg", jpeg); kind != "image/jpeg" || msg != "" {
		t.Fatalf("jpeg: %s %s", kind, msg)
	}
	if _, msg := Kind("big.jpg", append(jpeg, make([]byte, MaxBytes)...)); msg == "" {
		t.Fatal("over 100 KB was accepted")
	}
	if _, msg := Kind("note.txt", []byte("hello")); msg == "" {
		t.Fatal("text was accepted")
	}
	pdf := []byte("%PDF-1.4\n1234 5678 9012\n")
	if _, msg := Kind("scan.pdf", pdf); msg == "" {
		t.Fatal("aadhaar digits in a text pdf were accepted")
	}
}
