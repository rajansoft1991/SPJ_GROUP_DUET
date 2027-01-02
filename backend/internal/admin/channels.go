package admin

import (
	"context"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Channel settings for this company. Secrets are sealed; GET only says whether one is saved.

type emailSettings struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	From        string `json:"from"`
	Password    string `json:"password,omitempty"`
	PasswordSet bool   `json:"passwordSet"`
}

type smsSettings struct {
	Enabled   bool   `json:"enabled"`
	Provider  string `json:"provider"`
	Sender    string `json:"sender"`
	APIURL    string `json:"apiUrl"`
	APIKey    string `json:"apiKey,omitempty"`
	APIKeySet bool   `json:"apiKeySet"`
}

type whatsappSettings struct {
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"`
	PhoneNumberID string `json:"phoneNumberId"`
	APIURL        string `json:"apiUrl"`
	Token         string `json:"token,omitempty"`
	TokenSet      bool   `json:"tokenSet"`
}

type channelSettings struct {
	Email    emailSettings    `json:"email"`
	SMS      smsSettings      `json:"sms"`
	WhatsApp whatsappSettings `json:"whatsapp"`
	CanEdit  bool             `json:"canEdit"`
}

type storedChannels struct {
	email          emailSettings
	emailSealed    []byte
	sms            smsSettings
	smsSealed      []byte
	whatsapp       whatsappSettings
	whatsappSealed []byte
}

func (h *Handler) getChannels(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	var out channelSettings
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		st, err := loadChannels(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		out = publicChannels(st)
		out.CanEdit = q.scope.Perms.Can("admin.company", authz.Edit)
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) saveEmailChannel(w http.ResponseWriter, r *http.Request) {
	var in emailSettings
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Host, in.User, in.From = strings.TrimSpace(in.Host), strings.TrimSpace(in.User), strings.TrimSpace(in.From)
	h.saveChannel(w, r, "email", func(st storedChannels) (storedChannels, map[string]string, []byte, error) {
		same := emailIdentity(st.email) == emailIdentity(in)
		if f := checkEmail(in, (same && len(st.emailSealed) > 0) || in.Password != ""); len(f) > 0 {
			return st, f, nil, nil
		}
		if in.Password == "" && !same && len(st.emailSealed) > 0 {
			return st, map[string]string{"password": "Enter the SMTP password again because the server or login changed."}, nil, nil
		}
		sealed := st.emailSealed
		if in.Password != "" {
			var err error
			sealed, err = h.auth.SealChannelSecret([]byte(in.Password))
			if err != nil {
				return st, nil, nil, err
			}
		} else if !same {
			sealed = nil
		}
		st.email = emailSettings{Enabled: in.Enabled, Host: in.Host, Port: in.Port, User: in.User, From: in.From}
		st.emailSealed = sealed
		return st, nil, sealed, nil
	})
}

func (h *Handler) saveSMSChannel(w http.ResponseWriter, r *http.Request) {
	var in smsSettings
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Provider, in.Sender, in.APIURL = strings.TrimSpace(in.Provider), strings.TrimSpace(in.Sender), strings.TrimSpace(in.APIURL)
	h.saveChannel(w, r, "sms", func(st storedChannels) (storedChannels, map[string]string, []byte, error) {
		same := smsIdentity(st.sms) == smsIdentity(in)
		if f := checkSMS(in, (same && len(st.smsSealed) > 0) || in.APIKey != ""); len(f) > 0 {
			return st, f, nil, nil
		}
		if in.APIKey == "" && !same && len(st.smsSealed) > 0 {
			return st, map[string]string{"apiKey": "Enter the SMS API key again because the provider or address changed."}, nil, nil
		}
		sealed := st.smsSealed
		if in.APIKey != "" {
			var err error
			sealed, err = h.auth.SealChannelSecret([]byte(in.APIKey))
			if err != nil {
				return st, nil, nil, err
			}
		} else if !same {
			sealed = nil
		}
		st.sms = smsSettings{Enabled: in.Enabled, Provider: in.Provider, Sender: in.Sender, APIURL: in.APIURL}
		st.smsSealed = sealed
		return st, nil, sealed, nil
	})
}

func (h *Handler) saveWhatsAppChannel(w http.ResponseWriter, r *http.Request) {
	var in whatsappSettings
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Provider, in.PhoneNumberID, in.APIURL = strings.TrimSpace(in.Provider), strings.TrimSpace(in.PhoneNumberID), strings.TrimSpace(in.APIURL)
	h.saveChannel(w, r, "whatsapp", func(st storedChannels) (storedChannels, map[string]string, []byte, error) {
		same := whatsappIdentity(st.whatsapp) == whatsappIdentity(in)
		if f := checkWhatsApp(in, (same && len(st.whatsappSealed) > 0) || in.Token != ""); len(f) > 0 {
			return st, f, nil, nil
		}
		if in.Token == "" && !same && len(st.whatsappSealed) > 0 {
			return st, map[string]string{"token": "Enter the access token again because the provider or address changed."}, nil, nil
		}
		sealed := st.whatsappSealed
		if in.Token != "" {
			var err error
			sealed, err = h.auth.SealChannelSecret([]byte(in.Token))
			if err != nil {
				return st, nil, nil, err
			}
		} else if !same {
			sealed = nil
		}
		st.whatsapp = whatsappSettings{Enabled: in.Enabled, Provider: in.Provider, PhoneNumberID: in.PhoneNumberID, APIURL: in.APIURL}
		st.whatsappSealed = sealed
		return st, nil, sealed, nil
	})
}

func (h *Handler) saveChannel(w http.ResponseWriter, r *http.Request, kind string, apply func(storedChannels) (storedChannels, map[string]string, []byte, error)) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	var fields map[string]string
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('channel:' || $1::text, 0))`, q.company); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO company_channel_settings (company_id) VALUES ($1) ON CONFLICT (company_id) DO NOTHING`, q.company); err != nil {
			return err
		}
		before, err := loadChannels(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		next, f, _, err := apply(before)
		if err != nil {
			return err
		}
		if len(f) > 0 {
			fields = f
			return nil
		}
		if err := saveChannelKind(q.ctx, tx, q.company, q.p.UserID, kind, next); err != nil {
			return err
		}
		q.audit(tx, "settings.channel_saved", "company", q.company.String(), map[string]any{
			"channel": kind, "enabled": channelEnabled(kind, next),
		})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func channelEnabled(kind string, st storedChannels) bool {
	switch kind {
	case "email":
		return st.email.Enabled
	case "sms":
		return st.sms.Enabled
	default:
		return st.whatsapp.Enabled
	}
}

func publicChannels(st storedChannels) channelSettings {
	email := st.email
	email.Password = ""
	email.PasswordSet = len(st.emailSealed) > 0
	if email.Port == 0 {
		email.Port = 587
	}
	sms := st.sms
	sms.APIKey = ""
	sms.APIKeySet = len(st.smsSealed) > 0
	wa := st.whatsapp
	wa.Token = ""
	wa.TokenSet = len(st.whatsappSealed) > 0
	return channelSettings{Email: email, SMS: sms, WhatsApp: wa}
}

func loadChannels(ctx context.Context, tx pgx.Tx, company uuid.UUID) (storedChannels, error) {
	var st storedChannels
	err := tx.QueryRow(ctx, `
		SELECT email_enabled, email_host, email_port, email_user, email_from, email_password_sealed,
		       sms_enabled, sms_provider, sms_sender, sms_api_url, sms_api_key_sealed,
		       whatsapp_enabled, whatsapp_provider, whatsapp_phone_id, whatsapp_api_url, whatsapp_token_sealed
		FROM company_channel_settings WHERE company_id=$1`, company).Scan(
		&st.email.Enabled, &st.email.Host, &st.email.Port, &st.email.User, &st.email.From, &st.emailSealed,
		&st.sms.Enabled, &st.sms.Provider, &st.sms.Sender, &st.sms.APIURL, &st.smsSealed,
		&st.whatsapp.Enabled, &st.whatsapp.Provider, &st.whatsapp.PhoneNumberID, &st.whatsapp.APIURL, &st.whatsappSealed)
	if err == pgx.ErrNoRows {
		st.email.Port = 587
		return st, nil
	}
	return st, err
}

func saveChannels(ctx context.Context, tx pgx.Tx, company, user uuid.UUID, st storedChannels) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO company_channel_settings (
		  company_id, email_enabled, email_host, email_port, email_user, email_from, email_password_sealed,
		  sms_enabled, sms_provider, sms_sender, sms_api_url, sms_api_key_sealed,
		  whatsapp_enabled, whatsapp_provider, whatsapp_phone_id, whatsapp_api_url, whatsapp_token_sealed,
		  updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,now())
		ON CONFLICT (company_id) DO UPDATE SET
		  email_enabled=EXCLUDED.email_enabled, email_host=EXCLUDED.email_host, email_port=EXCLUDED.email_port,
		  email_user=EXCLUDED.email_user, email_from=EXCLUDED.email_from, email_password_sealed=EXCLUDED.email_password_sealed,
		  sms_enabled=EXCLUDED.sms_enabled, sms_provider=EXCLUDED.sms_provider, sms_sender=EXCLUDED.sms_sender,
		  sms_api_url=EXCLUDED.sms_api_url, sms_api_key_sealed=EXCLUDED.sms_api_key_sealed,
		  whatsapp_enabled=EXCLUDED.whatsapp_enabled, whatsapp_provider=EXCLUDED.whatsapp_provider,
		  whatsapp_phone_id=EXCLUDED.whatsapp_phone_id, whatsapp_api_url=EXCLUDED.whatsapp_api_url,
		  whatsapp_token_sealed=EXCLUDED.whatsapp_token_sealed, updated_by=EXCLUDED.updated_by, updated_at=now()`,
		company, st.email.Enabled, st.email.Host, portOrDefault(st.email.Port), st.email.User, st.email.From, st.emailSealed,
		st.sms.Enabled, st.sms.Provider, st.sms.Sender, st.sms.APIURL, st.smsSealed,
		st.whatsapp.Enabled, st.whatsapp.Provider, st.whatsapp.PhoneNumberID, st.whatsapp.APIURL, st.whatsappSealed,
		user)
	return err
}

func emailIdentity(in emailSettings) string {
	return strings.Join([]string{in.Host, strconv.Itoa(portOrDefault(in.Port)), in.User, in.From}, "\n")
}

func smsIdentity(in smsSettings) string {
	return strings.Join([]string{in.Provider, in.Sender, in.APIURL}, "\n")
}

func whatsappIdentity(in whatsappSettings) string {
	return strings.Join([]string{in.Provider, in.PhoneNumberID, in.APIURL}, "\n")
}

func saveChannelKind(ctx context.Context, tx pgx.Tx, company, user uuid.UUID, kind string, st storedChannels) error {
	switch kind {
	case "email":
		_, err := tx.Exec(ctx, `UPDATE company_channel_settings SET email_enabled=$2, email_host=$3, email_port=$4, email_user=$5, email_from=$6, email_password_sealed=$7, updated_by=$8, updated_at=now() WHERE company_id=$1`,
			company, st.email.Enabled, st.email.Host, portOrDefault(st.email.Port), st.email.User, st.email.From, st.emailSealed, user)
		return err
	case "sms":
		_, err := tx.Exec(ctx, `UPDATE company_channel_settings SET sms_enabled=$2, sms_provider=$3, sms_sender=$4, sms_api_url=$5, sms_api_key_sealed=$6, updated_by=$7, updated_at=now() WHERE company_id=$1`,
			company, st.sms.Enabled, st.sms.Provider, st.sms.Sender, st.sms.APIURL, st.smsSealed, user)
		return err
	default:
		_, err := tx.Exec(ctx, `UPDATE company_channel_settings SET whatsapp_enabled=$2, whatsapp_provider=$3, whatsapp_phone_id=$4, whatsapp_api_url=$5, whatsapp_token_sealed=$6, updated_by=$7, updated_at=now() WHERE company_id=$1`,
			company, st.whatsapp.Enabled, st.whatsapp.Provider, st.whatsapp.PhoneNumberID, st.whatsapp.APIURL, st.whatsappSealed, user)
		return err
	}
}

func portOrDefault(p int) int {
	if p == 0 {
		return 587
	}
	return p
}

func checkEmail(in emailSettings, haveSecret bool) map[string]string {
	f := map[string]string{}
	if utf8.RuneCountInString(in.Host) > 253 {
		f["host"] = "Keep the SMTP host under 253 characters."
	}
	if in.Port != 0 && (in.Port < 1 || in.Port > 65535) {
		f["port"] = "Enter a port from 1 to 65535."
	}
	if utf8.RuneCountInString(in.User) > 200 {
		f["user"] = "Keep the SMTP user under 200 characters."
	}
	if in.From != "" {
		if _, err := mail.ParseAddress(in.From); err != nil || strings.ContainsAny(in.From, "\r\n") {
			f["from"] = "Enter a valid From address."
		}
	}
	if utf8.RuneCountInString(in.Password) > 200 {
		f["password"] = "Keep the password under 200 characters."
	}
	if in.Enabled {
		if in.Host == "" {
			f["host"] = "Enter the SMTP host."
		}
		if in.From == "" {
			f["from"] = "Enter the From address."
		}
		if in.Port == 0 {
			f["port"] = "Enter the SMTP port."
		}
		if !haveSecret {
			f["password"] = "Enter the SMTP password."
		}
	}
	return f
}

func checkSMS(in smsSettings, haveSecret bool) map[string]string {
	f := map[string]string{}
	checkText(f, "provider", in.Provider, 80, "Keep the provider name under 80 characters.")
	checkText(f, "sender", in.Sender, 20, "Keep the sender ID under 20 characters.")
	checkAPIURL(f, in.APIURL)
	if utf8.RuneCountInString(in.APIKey) > 400 {
		f["apiKey"] = "Keep the API key under 400 characters."
	}
	if in.Enabled {
		if in.Provider == "" {
			f["provider"] = "Enter the SMS provider."
		}
		if in.Sender == "" {
			f["sender"] = "Enter the sender ID."
		}
		if in.APIURL == "" {
			f["apiUrl"] = "Enter the SMS API address."
		}
		if !haveSecret {
			f["apiKey"] = "Enter the SMS API key."
		}
	}
	return f
}

func checkWhatsApp(in whatsappSettings, haveSecret bool) map[string]string {
	f := map[string]string{}
	checkText(f, "provider", in.Provider, 80, "Keep the provider name under 80 characters.")
	checkText(f, "phoneNumberId", in.PhoneNumberID, 40, "Keep the phone number ID under 40 characters.")
	checkAPIURL(f, in.APIURL)
	if utf8.RuneCountInString(in.Token) > 800 {
		f["token"] = "Keep the access token under 800 characters."
	}
	if in.Enabled {
		if in.Provider == "" {
			f["provider"] = "Enter the WhatsApp provider."
		}
		if in.PhoneNumberID == "" {
			f["phoneNumberId"] = "Enter the phone number ID."
		}
		if in.APIURL == "" {
			f["apiUrl"] = "Enter the WhatsApp API address."
		}
		if !haveSecret {
			f["token"] = "Enter the access token."
		}
	}
	return f
}

func checkText(f map[string]string, key, v string, max int, msg string) {
	if utf8.RuneCountInString(v) > max {
		f[key] = msg
	}
}

func checkAPIURL(f map[string]string, raw string) {
	if raw == "" {
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(raw, "\r\n") {
		f["apiUrl"] = "Enter an https API address."
	}
}
