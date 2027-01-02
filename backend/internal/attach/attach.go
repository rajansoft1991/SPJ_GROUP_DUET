// Package attach checks identity photos and papers before they are stored.
// Each file is at most 100 KB. JPEG, PNG and PDF only. Raw Aadhaar is refused.
package attach

import (
	"bytes"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxBytes = 100 * 1024

var aadhaarDigits = regexp.MustCompile(`\d{12}`)

// Kind returns the stored content type, or a message when the file cannot be kept.
func Kind(name string, body []byte) (string, string) {
	if len(body) == 0 {
		return "", "Choose a file."
	}
	if len(body) > MaxBytes {
		return "", "Each file can be at most 100 KB."
	}
	if looksLikeAadhaar(name, body) {
		return "", "Do not upload an Aadhaar number. Keep a masked reference instead."
	}
	switch {
	case len(body) >= 3 && body[0] == 0xff && body[1] == 0xd8 && body[2] == 0xff:
		return "image/jpeg", ""
	case len(body) >= 8 && bytes.Equal(body[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png", ""
	case len(body) >= 4 && string(body[:4]) == "%PDF":
		return "application/pdf", ""
	default:
		return "", "Use a JPEG, PNG or PDF file."
	}
}

func looksLikeAadhaar(name string, body []byte) bool {
	if strings.Contains(strings.ToLower(name), "aadhaar") || strings.Contains(strings.ToLower(name), "aadhar") {
		return true
	}
	if !mostlyText(body) {
		return false
	}
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, string(body))
	return aadhaarDigits.MatchString(digits)
}

func mostlyText(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	text := 0
	for _, b := range body {
		if b == '\n' || b == '\r' || b == '\t' || (b >= 32 && b < 127) {
			text++
		}
	}
	return text*10 >= len(body)*8
}

// Expires is 30 days after upload. A download after that is refused.
func Expires(now time.Time) time.Time { return now.Add(30 * 24 * time.Hour) }

// SafeName keeps a short file name without a path.
func SafeName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		return "file"
	}
	if utf8.RuneCountInString(name) > 80 {
		i := 0
		for n := 0; n < 80; n++ {
			_, size := utf8.DecodeRuneInString(name[i:])
			i += size
		}
		name = name[:i]
	}
	return name
}
