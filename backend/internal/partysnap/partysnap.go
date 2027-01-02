// Package partysnap reads the party snapshot a Common document keeps (T50).
package partysnap

import (
	"encoding/json"
	"strings"

	"spjerp/internal/tax"
)

// Resource is the screen whose View right shows group Party contacts and addresses.
const Resource = "master.party"

// Address is one group Party address as the document saved it.
type Address struct {
	Purpose    string `json:"purpose"`
	Label      string `json:"label,omitempty"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2,omitempty"`
	Line3      string `json:"line3,omitempty"`
	Place      string `json:"place,omitempty"`
	District   string `json:"district,omitempty"`
	State      string `json:"state,omitempty"`
	PostOffice string `json:"postOffice,omitempty"`
	PIN        string `json:"pin,omitempty"`
}

// Contact is one group Party contact as the document saved it.
type Contact struct {
	Purpose     string `json:"purpose"`
	Name        string `json:"name"`
	Designation string `json:"designation,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	Mobile      string `json:"mobile,omitempty"`
	WhatsApp    string `json:"whatsapp,omitempty"`
	Landline    string `json:"landline,omitempty"`
	Email       string `json:"email,omitempty"`
}

// Group is the group Party part of a snapshot.
type Group struct {
	Status    string    `json:"status"`
	PartyCode string    `json:"partyCode,omitempty"`
	Addresses []Address `json:"addresses,omitempty"`
	Contacts  []Contact `json:"contacts,omitempty"`
}

// View prepares a stored snapshot for a reader. A snapshot saved before T50 is marked "legacy"
// and keeps every value it had. Group Party contacts and addresses are shown only to a reader
// who may view group parties; anyone else is told they are withheld.
func View(raw json.RawMessage, mayViewParty bool) json.RawMessage {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	g, ok := m["partySnapshot"]
	switch {
	case !ok:
		m["partySnapshot"] = json.RawMessage(`{"status":"legacy"}`)
	case !mayViewParty:
		var s Group
		if json.Unmarshal(g, &s) == nil && s.Status == "captured" {
			m["partySnapshot"] = json.RawMessage(`{"status":"withheld"}`)
		} else {
			return raw
		}
	default:
		return raw
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// Whole prepares a snapshot column added by T50: a missing one is legacy.
func Whole(raw json.RawMessage, mayViewParty bool) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{"partySnapshot":{"status":"legacy"}}`)
	}
	return View(Named(raw), mayViewParty)
}

// Named adds the state's name to a snapshot stored with only its state code.
func Named(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	if _, ok := m["state"]; ok {
		return raw
	}
	var code string
	if json.Unmarshal(m["stateCode"], &code) != nil {
		return raw
	}
	m["state"], _ = json.Marshal(tax.StateName(code))
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

// Lines are up to two saved group Party details a printed document adds under the party's address.
func Lines(raw json.RawMessage) []string {
	var s struct {
		Group Group `json:"partySnapshot"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	var out []string
	for _, a := range s.Group.Addresses {
		out = append(out, a.Purpose+": "+join(a.Line1, a.Line2, a.Line3, a.Place, a.District, a.State, a.PIN))
	}
	for _, c := range s.Group.Contacts {
		phone := c.Mobile
		if phone != "" && c.CountryCode != "" {
			phone = "+" + c.CountryCode + " " + phone
		}
		out = append(out, "Contact: "+join(c.Name, phone, c.Email))
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}
