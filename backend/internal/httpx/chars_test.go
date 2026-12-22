package httpx

import "testing"

func TestCharCountAndClipUseCharacters(t *testing.T) {
	hindi := "क्षमा" // more UTF-8 bytes than characters
	if CharCount(hindi) >= len(hindi) {
		t.Fatalf("CharCount(%q) = %d, bytes = %d", hindi, CharCount(hindi), len(hindi))
	}
	if CharCount("Head office") != 11 {
		t.Fatalf("English count = %d", CharCount("Head office"))
	}
	mixed := "HO कार्यालय"
	if got := ClipChars(mixed, 4); got != "HO क" {
		t.Fatalf("ClipChars = %q", got)
	}
	if ClipChars("abc", 8) != "abc" {
		t.Fatal("short text was clipped")
	}
}
