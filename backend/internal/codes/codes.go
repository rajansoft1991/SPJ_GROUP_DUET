// Package codes holds the identity-code rules of CODE-LOCK-01 (B04): the format of a new code at
// each organisation level, and the messages people see. A code is checked only when it is created;
// afterwards it is locked, and existing codes of any length stay as they are.
//
// The check trims the value, checks the allowed ASCII characters before uppercasing, then
// uppercases and checks the length. A value is never truncated, padded, replaced or converted in
// any other way: what fails is refused with a message for its field.
package codes

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Level is one of the organisation levels whose codes this package checks.
type Level string

const (
	Group       Level = "group"
	Category    Level = "category"
	SubCategory Level = "subCategory"
	Type        Level = "type"
	Company     Level = "company"
	// Branch covers a branch, a head office and a location (group branch): they share one code.
	Branch Level = "branch"
)

// Messages shown at the code field.
const (
	MsgFour      = "Enter exactly 4 letters or digits, e.g. AB12."
	MsgGroup     = "Enter exactly 4 characters starting with a letter. Use letters, digits or underscores, e.g. GRP1."
	MsgNode      = "Enter 5 to 30 characters starting with a letter. Use letters, digits or underscores."
	MsgDuplicate = "This code is already in use. Enter a different code."
	MsgLocked    = "Code is locked after creation."
)

var (
	alnum     = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	wordFirst = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	// Stored forms, used to tell whether an existing code meets today's rule (for example before a
	// location is mapped to a new branch). The database checks the same patterns (00045).
	fourStored  = regexp.MustCompile(`^[A-Z0-9]{4}$`)
	groupStored = regexp.MustCompile(`^[A-Z][A-Z0-9_]{3}$`)
	nodeStored  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{4,29}$`)
)

// Check returns the canonical (trimmed, uppercased) code, or a message when the value cannot be
// a new code at this level.
func Check(l Level, raw string) (string, string) {
	v := strings.TrimSpace(raw)
	switch l {
	case Company, Branch:
		if !alnum.MatchString(v) {
			return "", MsgFour
		}
		if v = strings.ToUpper(v); len(v) != 4 {
			return "", MsgFour
		}
	case Group:
		if !wordFirst.MatchString(v) {
			return "", MsgGroup
		}
		if v = strings.ToUpper(v); len(v) != 4 {
			return "", MsgGroup
		}
	case Category, SubCategory, Type:
		if !wordFirst.MatchString(v) {
			return "", MsgNode
		}
		if v = strings.ToUpper(v); len(v) < 5 || len(v) > 30 {
			return "", MsgNode
		}
	default:
		return "", "Unknown level."
	}
	return v, ""
}

// Conforms reports whether a stored code already meets the rule for new codes at its level.
func Conforms(l Level, stored string) bool {
	switch l {
	case Company, Branch:
		return fourStored.MatchString(stored)
	case Group:
		return groupStored.MatchString(stored)
	case Category, SubCategory, Type:
		return nodeStored.MatchString(stored)
	}
	return false
}

// Hint is the short help shown under the code field when adding.
func Hint(l Level) string {
	switch l {
	case Company, Branch:
		return MsgFour
	case Group:
		return MsgGroup
	}
	return MsgNode
}

// Sent is the code field of a request as it arrived: left out, sent as null, or sent as a string.
// A *string cannot tell null from left out, and an update must refuse null (CR1-2).
type Sent struct {
	Given bool   // the field was in the request, as a string or as null
	Null  bool   // the field was null
	Value string // the string sent; empty when left out or null
}

// UnmarshalJSON records that the field was present and whether it was null. Any other JSON type
// is an error, so the request is refused as malformed.
func (s *Sent) UnmarshalJSON(b []byte) error {
	s.Given = true
	if string(b) == "null" {
		s.Null, s.Value = true, ""
		return nil
	}
	return json.Unmarshal(b, &s.Value)
}

// Keeps reports whether an update keeps the stored code: the field left out, or the stored code
// sent back exactly or as the same code (trimmed, case ignored, the comparison used for duplicates
// on Add). Null, blank and any other code do not keep it and are refused at the code field.
// Stored codes of any length are kept as they are.
func (s Sent) Keeps(stored string) bool {
	if !s.Given {
		return true
	}
	if s.Null {
		return false
	}
	if s.Value == stored {
		return true
	}
	v := strings.ToUpper(strings.TrimSpace(s.Value))
	return v != "" && v == strings.ToUpper(strings.TrimSpace(stored))
}

// Same reports whether an update's code names the stored code: omitted (nil), sent back exactly as
// stored (an older code may keep lower case or spaces), or equal after trimming and uppercasing.
// A blank value is not the same as an omitted one. Handlers that can receive null use Sent.
func Same(sent *string, stored string) bool {
	if sent == nil {
		return true
	}
	return Sent{Given: true, Value: *sent}.Keeps(stored)
}
