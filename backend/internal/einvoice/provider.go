package einvoice

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"
)

// Result is what the portal answers when it registers a document.
type Result struct {
	IRN           string
	AckNo         string
	AckAt         time.Time
	SignedInvoice string
	SignedQR      string
}

// Provider reaches the Invoice Registration Portal.
type Provider interface {
	Generate(ctx context.Context, p *Payload) (*Result, error)
	Cancel(ctx context.Context, irn, reason, remark string) (time.Time, error)
}

// RefusedError is the portal saying no; its message is shown to the user and kept on the record.
type RefusedError struct{ Message string }

func (e *RefusedError) Error() string { return e.Message }

// ErrLiveNotReady means live mode is chosen but no GSP connection has been built for it yet.
var ErrLiveNotReady = errors.New("live e-invoicing is not connected yet")

// CancelReasons are the portal's cancellation reason codes.
var CancelReasons = map[string]string{"1": "Duplicate", "2": "Data entry mistake", "3": "Order cancelled", "4": "Other"}

// IRN is the portal's invoice reference number: SHA-256 of the seller GSTIN, the financial year,
// the document type and the document number. The portal works it out the same way.
func IRN(gstin, fiscalYear, docType, docNo string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(gstin + fiscalYear + docType + docNo)))
	return hex.EncodeToString(sum[:])
}

// sandbox answers like the portal without leaving the server. Its IRNs are real hashes, but its
// signatures are not the portal's: a sandbox IRN is for testing and is marked so wherever it shows.
type sandbox struct {
	fiscalStart int
	now         func() time.Time
}

// SandboxIssuer is the issuer written into sandbox-signed QR codes, so they can never pass for real ones.
const SandboxIssuer = "SPJ_GROUP_DUET sandbox (not the GST portal)"

var sandboxKey = []byte("spj-group-duet-einvoice-sandbox")

func (s *sandbox) Generate(_ context.Context, p *Payload) (*Result, error) {
	dt, err := time.Parse("02/01/2006", p.DocDtls.Dt)
	if err != nil {
		return nil, &RefusedError{"Invalid document date."}
	}
	now := s.now()
	irn := IRN(p.Seller.Gstin, FiscalYear(dt, s.fiscalStart), p.DocDtls.Typ, p.DocDtls.No)
	n, err := rand.Int(rand.Reader, big.NewInt(1e12))
	if err != nil {
		return nil, err
	}
	ack := fmt.Sprintf("%03d%012d", now.Year()%1000, n.Int64())
	mainHSN := ""
	if len(p.Items) > 0 {
		mainHSN = p.Items[0].HsnCd
	}
	qr := map[string]any{
		"SellerGstin": p.Seller.Gstin, "BuyerGstin": p.Buyer.Gstin, "DocNo": p.DocDtls.No, "DocTyp": p.DocDtls.Typ,
		"DocDt": p.DocDtls.Dt, "TotInvVal": p.ValDtls.TotInvVal, "ItemCnt": len(p.Items), "MainHsnCode": mainHSN,
		"Irn": irn, "IrnDt": now.Format("2006-01-02 15:04:05"),
	}
	signedQR, err := sign(qr)
	if err != nil {
		return nil, err
	}
	full := map[string]any{"AckNo": ack, "AckDt": now.Format("2006-01-02 15:04:05"), "Irn": irn, "Invoice": p}
	signedInv, err := sign(full)
	if err != nil {
		return nil, err
	}
	return &Result{IRN: irn, AckNo: ack, AckAt: now, SignedInvoice: signedInv, SignedQR: signedQR}, nil
}

func (s *sandbox) Cancel(_ context.Context, _, _, _ string) (time.Time, error) {
	return s.now(), nil
}

// sign makes a JWT in the shape the portal uses, signed with the sandbox key.
func sign(data any) (string, error) {
	inner, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	head, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT", "kid": "SANDBOX"})
	body, _ := json.Marshal(map[string]string{"data": string(inner), "iss": SandboxIssuer})
	enc := base64.RawURLEncoding
	msg := enc.EncodeToString(head) + "." + enc.EncodeToString(body)
	mac := hmac.New(sha256.New, sandboxKey)
	mac.Write([]byte(msg))
	return msg + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// live will reach the portal through the company's GSP. Each GSP has its own API, so the
// connection is added once the company has chosen one and holds its credentials.
type live struct {
	settings Settings
}

func (l *live) Generate(context.Context, *Payload) (*Result, error) { return nil, ErrLiveNotReady }

func (l *live) Cancel(context.Context, string, string, string) (time.Time, error) {
	return time.Time{}, ErrLiveNotReady
}

// For picks the provider a company's settings call for.
func For(s Settings, fiscalStart int) Provider {
	if s.Mode == ModeLive {
		return &live{settings: s}
	}
	return &sandbox{fiscalStart: fiscalStart, now: func() time.Time { return time.Now().UTC() }}
}

// SecretNames are the environment variables that hold a company's GSP secrets.
func SecretNames(companyCode string) (clientSecret, password string) {
	c := envCode(companyCode)
	return "EINVOICE_" + c + "_CLIENT_SECRET", "EINVOICE_" + c + "_PASSWORD"
}

// envCode writes a company code as it goes into an environment variable's name.
func envCode(companyCode string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, companyCode))
}

// SecretsSet says which of the company's GSP secrets the server has.
func SecretsSet(companyCode string) (clientSecret, password bool) {
	a, b := SecretNames(companyCode)
	return os.Getenv(a) != "", os.Getenv(b) != ""
}
