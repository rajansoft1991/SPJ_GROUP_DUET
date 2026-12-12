package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters (OWASP-recommended range). Stored in each hash, so they can be raised later.
const (
	argonMemory      = 64 * 1024 // KiB
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLen     = 16
	argonKeyLen      = 32
)

// Password policy, mirrored by the web app's live checklist.
const (
	MinPasswordLength = 10
	MaxPasswordLength = 128
	PasswordHistory   = 5 // the current password plus the 4 before it
)

var b64 = base64.RawStdEncoding

// dummyHash lets failed lookups spend the same time as a real check, so response
// times do not reveal whether an email is registered.
var dummyHash = mustHash("not-a-real-password-0000")

func HashPassword(pw string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonIterations, argonMemory, argonParallelism, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func VerifyPassword(pw, encoded string) bool {
	parts := strings.Split(encoded, "$") // "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func mustHash(pw string) string {
	h, err := HashPassword(pw)
	if err != nil {
		panic(err)
	}
	return h
}

var commonPasswords = []string{"password", "passw0rd", "12345678", "qwerty", "letmein", "welcome", "admin123", "iloveyou"}

// PolicyProblems lists every rule the password breaks; empty means it is acceptable.
func PolicyProblems(pw, email string) []string {
	var problems []string
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLength {
		problems = append(problems, fmt.Sprintf("Use at least %d characters.", MinPasswordLength))
	}
	if n > MaxPasswordLength {
		problems = append(problems, fmt.Sprintf("Use at most %d characters.", MaxPasswordLength))
	}
	var upper, lower, digit, symbol bool
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r) || r == ' ':
			symbol = true
		}
	}
	if !upper || !lower {
		problems = append(problems, "Mix upper and lower case letters.")
	}
	if !digit {
		problems = append(problems, "Include a number.")
	}
	if !symbol {
		problems = append(problems, "Include a symbol, such as ! @ # or $.")
	}
	lowerPw := strings.ToLower(pw)
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 3 && strings.Contains(lowerPw, local) {
		problems = append(problems, "Do not include your email name.")
	}
	for _, c := range commonPasswords {
		if strings.Contains(lowerPw, c) {
			problems = append(problems, "Avoid common words such as \"password\" or \"12345678\".")
			break
		}
	}
	return problems
}
