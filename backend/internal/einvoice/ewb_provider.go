package einvoice

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"time"
)

// EWBResult is what the portal answers when it makes an e-way bill.
type EWBResult struct {
	No        string
	At        time.Time
	ValidUpto *time.Time // empty while Part B is still to be given
}

// VehicleUpdate is a change to Part B on the way.
type VehicleUpdate struct {
	VehicleNo    string
	FromPlace    string
	Reason       string
	Remark       string
	TransMode    string
	TransDocNo   string
	TransDocDate string
	// First is true when the e-way bill had no vehicle yet: the validity starts now.
	First       bool
	DistanceKm  int
	VehicleType string
}

// EWBProvider reaches the E-Way Bill portal.
type EWBProvider interface {
	GenerateEWB(ctx context.Context, p *EWBPayload) (*EWBResult, error)
	// UpdateVehicle changes Part B and returns the validity, which changes only the first time.
	UpdateVehicle(ctx context.Context, ewbNo string, u VehicleUpdate) (*time.Time, error)
	CancelEWB(ctx context.Context, ewbNo, reason, remark string) (time.Time, error)
}

// ErrEWBLiveNotReady is returned in live mode until the GSP's connection is added.
var ErrEWBLiveNotReady = errors.New("live e-way bills are not connected yet")

type ewbSandbox struct{ now func() time.Time }

func (s *ewbSandbox) GenerateEWB(_ context.Context, p *EWBPayload) (*EWBResult, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1e11))
	if err != nil {
		return nil, err
	}
	now := s.now()
	res := &EWBResult{No: fmt.Sprintf("1%011d", n.Int64()), At: now}
	if p.VehicleNo != "" || (p.TransMode != "1" && p.TransDocNo != "") {
		var km int
		fmt.Sscan(p.TransDistance, &km)
		v := Validity(now, km, p.VehicleType)
		res.ValidUpto = &v
	}
	return res, nil
}

func (s *ewbSandbox) UpdateVehicle(_ context.Context, _ string, u VehicleUpdate) (*time.Time, error) {
	if !u.First {
		return nil, nil
	}
	v := Validity(s.now(), u.DistanceKm, u.VehicleType)
	return &v, nil
}

func (s *ewbSandbox) CancelEWB(context.Context, string, string, string) (time.Time, error) {
	return s.now(), nil
}

// ewbLive will reach the portal through the company's GSP, once one is chosen.
type ewbLive struct{ settings EWBSettings }

func (l *ewbLive) GenerateEWB(context.Context, *EWBPayload) (*EWBResult, error) {
	return nil, ErrEWBLiveNotReady
}
func (l *ewbLive) UpdateVehicle(context.Context, string, VehicleUpdate) (*time.Time, error) {
	return nil, ErrEWBLiveNotReady
}
func (l *ewbLive) CancelEWB(context.Context, string, string, string) (time.Time, error) {
	return time.Time{}, ErrEWBLiveNotReady
}

// ForEWB picks the provider a company's e-way bill settings call for.
func ForEWB(s EWBSettings) EWBProvider {
	if s.Mode == ModeLive {
		return &ewbLive{settings: s}
	}
	return &ewbSandbox{now: func() time.Time { return time.Now().UTC() }}
}

// EWBSecretNames are the environment variables that hold a company's e-way bill GSP secrets.
func EWBSecretNames(companyCode string) (clientSecret, password string) {
	c := envCode(companyCode)
	return "EWAYBILL_" + c + "_CLIENT_SECRET", "EWAYBILL_" + c + "_PASSWORD"
}

// EWBSecretsSet says which of them the server has.
func EWBSecretsSet(companyCode string) (clientSecret, password bool) {
	a, b := EWBSecretNames(companyCode)
	return os.Getenv(a) != "", os.Getenv(b) != ""
}
