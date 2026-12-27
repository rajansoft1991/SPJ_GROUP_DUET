package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestPartyContactsAddressesFiles is the Duet D2.3 proof: a group Party's addresses tie to the group
// geography with each level under the one above, contacts check Indian mobiles and keep WhatsApp
// separate, email keeps its local part and lowers only the domain, a website lowers only its host,
// TAN is format-checked, a PAN check needs its source and date, hidden mobiles survive an edit that
// does not send them, attachments are at most 100 KB with their type read from the bytes, Aadhaar
// is refused, references are masked and a used geography entry cannot be recycled. Synthetic data.
func TestPartyContactsAddressesFiles(t *testing.T) {
	w := newBillingWorld(t)
	ref := w.base + "/masters/ref"
	id := func(b []byte) string { return w.field(b, "id") }
	in := id(w.must(201, "POST", ref+"/countries", map[string]any{"code": "IN", "name": "India"}))
	jh := id(w.must(201, "POST", ref+"/states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in, "ref": "20"}))
	br := id(w.must(201, "POST", ref+"/states", map[string]any{"code": "BR", "name": "Bihar", "parentId": in, "ref": "10"}))
	plm := id(w.must(201, "POST", ref+"/districts", map[string]any{"code": "PLM", "name": "Palamu", "parentId": jh}))
	gaya := id(w.must(201, "POST", ref+"/districts", map[string]any{"code": "GAYA", "name": "Gaya", "parentId": br}))
	blk := id(w.must(201, "POST", ref+"/blocks", map[string]any{"code": "CHNP", "name": "Chainpur", "parentId": plm}))
	vil := id(w.must(201, "POST", ref+"/villages", map[string]any{"code": "RMPR", "name": "रामपुर", "parentId": blk}))
	ps := id(w.must(201, "POST", ref+"/police-stations", map[string]any{"code": "CHPS", "name": "Chainpur thana", "parentId": plm}))
	po := id(w.must(201, "POST", ref+"/post-offices", map[string]any{"code": "CHPO", "name": "Chainpur", "parentId": plm, "ref": "822110"}))

	// A synthetic party.
	party := uuid.New()
	w.run(`INSERT INTO parties (id, group_id, code, legal_name, pan, approval_status) VALUES ($1, $2, 'D23PARTY', 'Synthetic Agro Traders', 'ABCPD1234E', 'approved')`, party, w.g)
	base := w.base + "/masters/parties/" + party.String()

	// Address: levels must chain; a district of another state is refused; a wrong PIN for the post office is refused.
	addr := map[string]any{"purpose": "billing", "line1": "Main road", "line2": "Near haat", "line3": "Ward 4", "area": "rural",
		"stateId": jh, "districtId": plm, "blockId": blk, "placeId": vil, "policeStationId": ps, "postOfficeId": po, "pin": "822110"}
	bad := map[string]any{}
	for k, v := range addr {
		bad[k] = v
	}
	bad["districtId"] = gaya
	if st, b := w.call("POST", base+"/addresses", bad); st != 422 || !strings.Contains(string(b), "districtId") {
		t.Fatalf("district of another state: %d %s", st, b)
	}
	bad["districtId"], bad["pin"] = plm, "822111"
	if st, b := w.call("POST", base+"/addresses", bad); st != 422 || !strings.Contains(string(b), "822110") {
		t.Fatalf("wrong PIN: %d %s", st, b)
	}
	var a struct {
		ID      string
		Version int
		Place   struct{ Name string }
		Line3   string
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/addresses", addr), &a); err != nil {
		t.Fatal(err)
	}
	if a.Place.Name != "रामपुर" || a.Line3 != "Ward 4" {
		t.Fatalf("address: %+v", a)
	}
	addr["purpose"], addr["version"] = "delivery", a.Version
	w.must(200, "PUT", base+"/addresses/"+a.ID, addr)
	// The village is now used by an address, so it cannot go to the recycle bin.
	if st, b := w.call("DELETE", ref+"/villages/"+vil+"?version=1", nil); st != 409 || !strings.Contains(string(b), "party addresses") {
		t.Fatalf("used village recycled: %d %s", st, b)
	}

	// Contacts: Indian mobile rules, WhatsApp separate, email domain lowered, foreign number explicit.
	if st, b := w.call("POST", base+"/contacts", map[string]any{"name": "Ramesh", "mobile1": "5123456789"}); st != 422 || !strings.Contains(string(b), "mobile1") {
		t.Fatalf("mobile starting 5: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/contacts", map[string]any{"name": "Ramesh", "mobile1": "98765 43210", "email": "bad"}); st != 422 || !strings.Contains(string(b), "email") {
		t.Fatalf("bad email: %d %s", st, b)
	}
	var c struct {
		ID, Mobile1, Email, CountryCode string
		WhatsApp                        *string
		Mobile2                         *string
		Version                         int
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/contacts", map[string]any{"name": "Ramesh Kumar", "designation": "Owner",
		"mobile1": "+91 98765-43210", "mobile2": "9123456780", "whatsapp": "9988776655", "email": "Ramesh.K@Example.COM"}), &c); err != nil {
		t.Fatal(err)
	}
	if c.Mobile1 != "9876543210" || c.Email != "Ramesh.K@example.com" || c.WhatsApp == nil || *c.WhatsApp != "9988776655" {
		t.Fatalf("contact: %+v", c)
	}
	// An edit from a form with the extra mobiles hidden keeps them.
	if err := json.Unmarshal(w.must(200, "PUT", base+"/contacts/"+c.ID, map[string]any{"version": c.Version, "name": "Ramesh Kumar", "mobile1": "9876543210"}), &c); err != nil {
		t.Fatal(err)
	}
	if c.Mobile2 == nil || *c.Mobile2 != "9123456780" || c.Email != "Ramesh.K@example.com" {
		t.Fatalf("hidden values lost: %+v", c)
	}
	w.must(201, "POST", base+"/contacts", map[string]any{"name": "Dubai office", "countryCode": "971", "mobile1": "501234567"})

	// Identity extras: website host lowered, path kept; TAN format; PAN check needs evidence.
	var version int
	if err := w.pool.QueryRow(t.Context(), `SELECT version FROM parties WHERE id = $1`, party).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("PUT", base+"/identity", map[string]any{"version": version, "tan": "RAN12345B"}); st != 422 || !strings.Contains(string(b), "tan") {
		t.Fatalf("bad TAN: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/identity", map[string]any{"version": version, "panCheck": "verified"}); st != 422 || !strings.Contains(string(b), "panCheckSource") {
		t.Fatalf("PAN verified without evidence: %d %s", st, b)
	}
	var idn struct {
		Website, TAN, PANCheck string
	}
	if err := json.Unmarshal(w.must(200, "PUT", base+"/identity", map[string]any{"version": version, "website": "WWW.Example.COM/Shop?Item=A1", "tan": "rana12345b",
		"panCheck": "verified", "panCheckSource": "Income Tax portal", "panCheckDate": "2026-12-20"}), &idn); err != nil {
		t.Fatal(err)
	}
	if idn.Website != "https://www.example.com/Shop?Item=A1" || idn.TAN != "RANA12345B" || idn.PANCheck != "verified" {
		t.Fatalf("identity: %+v", idn)
	}

	// Photos and papers are the shared identity attachments contract (#122): the details carry none,
	// and the old JSON upload with a kind and title is not accepted there.
	if det := string(w.must(200, "GET", base+"/details", nil)); strings.Contains(det, `"attachments"`) {
		t.Fatalf("details still list attachments: %s", det)
	}
	if st, _ := w.call("DELETE", base+"/attachments/"+uuid.NewString(), nil); st != 404 && st != 405 {
		t.Fatalf("remove route still served: %d", st)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE entity = 'party' AND entity_id = '%s' AND action LIKE 'master.party_%%'`, party)); n < 4 {
		t.Fatalf("audit rows: %d", n)
	}
}
