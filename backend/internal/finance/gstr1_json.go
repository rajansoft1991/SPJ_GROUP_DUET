package finance

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"encoding/json"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"strings"
	"time"

	"spjerp/internal/einvoice"
	"spjerp/internal/tax"
)

// The GSTR-1 file the GST portal takes (Returns › GSTR-1 › Prepare offline › Upload), in the shape
// its offline tool exports. Amounts are numbers in rupees, dates DD-MM-YYYY and the period MMYYYY.

type j1Item struct {
	Num    int       `json:"num"`
	ItmDet j1Amounts `json:"itm_det"`
}

type j1Amounts struct {
	Rt    json.Number `json:"rt"`
	Txval json.Number `json:"txval"`
	Iamt  json.Number `json:"iamt"`
	Camt  json.Number `json:"camt,omitempty"`
	Samt  json.Number `json:"samt,omitempty"`
	Csamt json.Number `json:"csamt"`
}

type j1Inv struct {
	Inum   string      `json:"inum"`
	Idt    string      `json:"idt"`
	Val    json.Number `json:"val"`
	Pos    string      `json:"pos,omitempty"`
	Rchrg  string      `json:"rchrg,omitempty"`
	InvTyp string      `json:"inv_typ,omitempty"`
	Itms   []j1Item    `json:"itms"`
}

type j1Party struct {
	Ctin string  `json:"ctin"`
	Inv  []j1Inv `json:"inv"`
}

type j1POS struct {
	Pos string  `json:"pos"`
	Inv []j1Inv `json:"inv"`
}

type j1Exp struct {
	ExpTyp string     `json:"exp_typ"`
	Inv    []j1ExpInv `json:"inv"`
}

type j1ExpInv struct {
	Inum string      `json:"inum"`
	Idt  string      `json:"idt"`
	Val  json.Number `json:"val"`
	Itms []j1Amounts `json:"itms"`
}

type j1B2CS struct {
	SplyTy string      `json:"sply_ty"`
	Pos    string      `json:"pos"`
	Typ    string      `json:"typ"`
	Rt     json.Number `json:"rt"`
	Txval  json.Number `json:"txval"`
	Iamt   json.Number `json:"iamt"`
	Camt   json.Number `json:"camt"`
	Samt   json.Number `json:"samt"`
	Csamt  json.Number `json:"csamt"`
}

type j1Note struct {
	Ntty   string      `json:"ntty"`
	NtNum  string      `json:"nt_num"`
	NtDt   string      `json:"nt_dt"`
	Val    json.Number `json:"val"`
	Pos    string      `json:"pos,omitempty"`
	Rchrg  string      `json:"rchrg,omitempty"`
	InvTyp string      `json:"inv_typ,omitempty"`
	Typ    string      `json:"typ,omitempty"` // unregistered: B2CL | EXPWP | EXPWOP
	Itms   []j1Item    `json:"itms"`
}

type j1NoteParty struct {
	Ctin string   `json:"ctin"`
	Nt   []j1Note `json:"nt"`
}

type j1Nil struct {
	SplyTy   string      `json:"sply_ty"`
	NilAmt   json.Number `json:"nil_amt"`
	ExptAmt  json.Number `json:"expt_amt"`
	NgsupAmt json.Number `json:"ngsup_amt"`
}

type j1NilTable struct {
	Inv []j1Nil `json:"inv"`
}

type j1HSN struct {
	Num   int         `json:"num"`
	HsnSc string      `json:"hsn_sc"`
	Desc  string      `json:"desc"`
	Uqc   string      `json:"uqc"`
	Qty   json.Number `json:"qty"`
	Rt    json.Number `json:"rt"`
	Txval json.Number `json:"txval"`
	Iamt  json.Number `json:"iamt"`
	Camt  json.Number `json:"camt"`
	Samt  json.Number `json:"samt"`
	Csamt json.Number `json:"csamt"`
}

type j1Doc struct {
	Num      int    `json:"num"`
	From     string `json:"from"`
	To       string `json:"to"`
	Totnum   int    `json:"totnum"`
	Cancel   int    `json:"cancel"`
	NetIssue int    `json:"net_issue"`
}

type j1DocDet struct {
	DocNum int     `json:"doc_num"`
	Docs   []j1Doc `json:"docs"`
}

type gstr1File struct {
	GSTIN    string             `json:"gstin"`
	FP       string             `json:"fp"`
	Version  string             `json:"version"`
	Hash     string             `json:"hash"`
	B2B      []j1Party          `json:"b2b,omitempty"`
	B2CL     []j1POS            `json:"b2cl,omitempty"`
	B2CS     []j1B2CS           `json:"b2cs,omitempty"`
	Exp      []j1Exp            `json:"exp,omitempty"`
	CDNR     []j1NoteParty      `json:"cdnr,omitempty"`
	CDNUR    []j1Note           `json:"cdnur,omitempty"`
	Nil      *j1NilTable        `json:"nil,omitempty"`
	HSN      map[string][]j1HSN `json:"hsn"`
	DocIssue struct {
		DocDet []j1DocDet `json:"doc_det"`
	} `json:"doc_issue"`
}

// jnum turns a stored decimal into a JSON number: "59.50" → 59.5, "0.00" → 0.
func jnum(s string) json.Number {
	s = strings.TrimPrefix(strings.TrimSpace(s), "+")
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "" || s == "-" || s == "-0" {
		return "0"
	}
	return json.Number(s)
}

// jdate turns 2026-11-05 into 05-11-2026.
func jdate(s string) string {
	if t, err := time.Parse(tax.DateLayout, s); err == nil {
		return t.Format("02-01-2006")
	}
	return s
}

func j1Items(rows []rateRow, withSplit bool) []j1Item {
	out := make([]j1Item, 0, len(rows))
	for i, r := range rows {
		a := j1Amounts{Rt: jnum(r.Rate), Txval: jnum(r.Taxable), Iamt: jnum(r.IGST), Csamt: jnum(r.Cess)}
		if withSplit {
			a.Camt, a.Samt = jnum(r.CGST), jnum(r.SGST)
		}
		out = append(out, j1Item{Num: i + 1, ItmDet: a})
	}
	return out
}

func j1Invoice(v gstInvoice, pos bool) j1Inv {
	inv := j1Inv{Inum: v.Number, Idt: jdate(v.Date), Val: jnum(v.Value), Itms: j1Items(v.Rows, true)}
	if pos {
		inv.Pos, inv.Rchrg, inv.InvTyp = v.POS, "N", "R"
	}
	return inv
}

// docNatures numbers the kinds of document in table 13 as the portal does.
var docNatures = map[string]int{"Invoices for outward supply": 1, "Debit note": 4, "Credit note": 5}

// buildGSTR1File turns a worked-out GSTR-1 into the portal's file.
func buildGSTR1File(gstin, month string, r gstr1) gstr1File {
	f := gstr1File{GSTIN: gstin, Version: "GST3.2", Hash: "hash", HSN: map[string][]j1HSN{}}
	if t, err := time.Parse("2006-01", month); err == nil {
		f.FP = t.Format("012006")
	}
	byParty := map[string]int{}
	for _, v := range r.B2B {
		i, ok := byParty[v.GSTIN]
		if !ok {
			f.B2B = append(f.B2B, j1Party{Ctin: v.GSTIN})
			i = len(f.B2B) - 1
			byParty[v.GSTIN] = i
		}
		f.B2B[i].Inv = append(f.B2B[i].Inv, j1Invoice(v, true))
	}
	byPOS := map[string]int{}
	for _, v := range r.B2CL {
		i, ok := byPOS[v.POS]
		if !ok {
			f.B2CL = append(f.B2CL, j1POS{Pos: v.POS})
			i = len(f.B2CL) - 1
			byPOS[v.POS] = i
		}
		inv := j1Invoice(v, false)
		for k := range inv.Itms {
			inv.Itms[k].ItmDet.Camt, inv.Itms[k].ItmDet.Samt = "", ""
		}
		f.B2CL[i].Inv = append(f.B2CL[i].Inv, inv)
	}
	for _, v := range r.B2CS {
		ty := "INTRA"
		if v.Inter {
			ty = "INTER"
		}
		f.B2CS = append(f.B2CS, j1B2CS{SplyTy: ty, Pos: v.POS, Typ: "OE", Rt: jnum(v.Rate), Txval: jnum(v.Taxable),
			Iamt: jnum(v.IGST), Camt: jnum(v.CGST), Samt: jnum(v.SGST), Csamt: jnum(v.Cess)})
	}
	byType := map[string]int{}
	for _, v := range r.Exports {
		typ := v.Type
		if typ == "" {
			typ = "WOPAY"
		}
		i, ok := byType[typ]
		if !ok {
			f.Exp = append(f.Exp, j1Exp{ExpTyp: typ})
			i = len(f.Exp) - 1
			byType[typ] = i
		}
		inv := j1ExpInv{Inum: v.Number, Idt: jdate(v.Date), Val: jnum(v.Value)}
		for _, row := range v.Rows {
			inv.Itms = append(inv.Itms, j1Amounts{Rt: jnum(row.Rate), Txval: jnum(row.Taxable), Iamt: jnum(row.IGST), Csamt: jnum(row.Cess)})
		}
		f.Exp[i].Inv = append(f.Exp[i].Inv, inv)
	}
	byNoteParty := map[string]int{}
	for _, n := range r.CDNR {
		i, ok := byNoteParty[n.GSTIN]
		if !ok {
			f.CDNR = append(f.CDNR, j1NoteParty{Ctin: n.GSTIN})
			i = len(f.CDNR) - 1
			byNoteParty[n.GSTIN] = i
		}
		f.CDNR[i].Nt = append(f.CDNR[i].Nt, j1Note{Ntty: n.NoteType, NtNum: n.Number, NtDt: jdate(n.Date), Val: jnum(n.Value),
			Pos: n.POS, Rchrg: "N", InvTyp: "R", Itms: j1Items(n.Rows, true)})
	}
	for _, n := range r.CDNUR {
		nt := j1Note{Ntty: n.NoteType, NtNum: n.Number, NtDt: jdate(n.Date), Val: jnum(n.Value), Typ: n.URType, Itms: j1Items(n.Rows, false)}
		if n.URType == "B2CL" {
			nt.Pos = n.POS
		}
		f.CDNUR = append(f.CDNUR, nt)
	}
	nilTypes := []string{"INTRB2B", "INTRAB2B", "INTRB2C", "INTRAB2C"} // in the order buildGSTR1 lists them
	var nils []j1Nil
	for i, n := range r.Nil {
		if i < len(nilTypes) && (n.NilRated != "0.00" || n.Exempted != "0.00" || n.NonGST != "0.00") {
			nils = append(nils, j1Nil{SplyTy: nilTypes[i], NilAmt: jnum(n.NilRated), ExptAmt: jnum(n.Exempted), NgsupAmt: jnum(n.NonGST)})
		}
	}
	if len(nils) > 0 {
		f.Nil = &j1NilTable{Inv: nils}
	}
	for _, part := range []string{"b2b", "b2c"} {
		rows := []j1HSN{}
		for i, h := range r.HSN[part] {
			desc, qty := "Goods", jnum(h.Quantity)
			if strings.HasPrefix(h.HSN, "99") {
				desc, qty = "Services", "0"
			}
			rows = append(rows, j1HSN{Num: i + 1, HsnSc: h.HSN, Desc: desc, Uqc: einvoice.UQC(h.Unit), Qty: qty, Rt: jnum(h.Rate),
				Txval: jnum(h.Taxable), Iamt: jnum(h.IGST), Camt: jnum(h.CGST), Samt: jnum(h.SGST), Csamt: jnum(h.Cess)})
		}
		f.HSN["hsn_"+part] = rows
	}
	byNature := map[int]int{}
	for _, d := range r.Docs {
		n := docNatures[d.Nature]
		if n == 0 {
			continue
		}
		i, ok := byNature[n]
		if !ok {
			f.DocIssue.DocDet = append(f.DocIssue.DocDet, j1DocDet{DocNum: n})
			i = len(f.DocIssue.DocDet) - 1
			byNature[n] = i
		}
		dd := &f.DocIssue.DocDet[i]
		dd.Docs = append(dd.Docs, j1Doc{Num: len(dd.Docs) + 1, From: d.From, To: d.To, Totnum: d.Total, Cancel: d.Cancelled, NetIssue: d.Net})
	}
	if f.DocIssue.DocDet == nil {
		f.DocIssue.DocDet = []j1DocDet{}
	}
	return f
}

// exportGSTR1File sends GSTR-1 as the portal's JSON file. It needs the state's GSTIN, which the
// file is for.
func (h *Handler) exportGSTR1File(w http.ResponseWriter, r *http.Request, q *req, g gstQuery, which string, r1 gstr1) {
	if which != "gstr1" {
		fail(w, r, invalid(map[string]string{"format": "Only GSTR-1 is uploaded as a file; GSTR-3B is keyed in on the portal."}))
		return
	}
	if g.gstin == "" {
		fail(w, r, conflict("no_gstin", "No GSTIN is on record for "+tax.StateName(g.state)+
			". Set it on a branch there in Administration › Branches; the file names the GSTIN it is for."))
		return
	}
	body, err := json.MarshalIndent(buildGSTR1File(g.gstin, g.month, r1), "", "  ")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if err := h.tx(q, resGST, authz.Download, func(tx pgx.Tx) error {
		q.audit(tx, "reports.gst_exported", "gst_return", "", map[string]any{"return": "gstr1", "format": "json", "month": g.month, "state": g.state, "gstin": g.gstin})
		return nil
	}); err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="GSTR1_`+g.gstin+`_`+strings.ReplaceAll(g.month, "-", "")+`.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
