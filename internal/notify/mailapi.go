package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Mail through a provider's API, for the accounts that no longer take a
// password over SMTP: Gmail (OAuth with a refresh token) and Microsoft 365
// (Graph, with the app's own credentials). Both first trade the credentials
// for a short-lived access token, which is kept until shortly before it ends.

var mailAPIKinds = []KindInfo{
	{Kind: "gmail-api", Label: "Gmail API", Docs: "https://developers.google.com/gmail/api/reference/rest/v1/users.messages/send", Fields: []Field{
		{Key: "client-id", Type: "text", Required: true, Placeholder: "….apps.googleusercontent.com"}, {Key: "client-secret", Type: "secret", Required: true, Placeholder: "GOCSPX-…"},
		{Key: "refresh-token", Type: "secret", Required: true, Placeholder: "1//…"},
		{Key: "from", Type: "text", Required: true, Placeholder: "alerts@example.com"}, {Key: "to", Type: "email-list", Required: true, Placeholder: "ops@example.com,oncall@example.com"},
		{Key: "endpoint", Type: "url", Default: "https://gmail.googleapis.com"}, {Key: "token-url", Type: "url", Default: "https://oauth2.googleapis.com/token"}, tplField}},
	{Kind: "msgraph-mail", Label: "Microsoft 365 mail", Docs: "https://learn.microsoft.com/graph/api/user-sendmail", Fields: []Field{
		{Key: "tenant", Type: "text", Required: true, Placeholder: "contoso.onmicrosoft.com"}, {Key: "client-id", Type: "text", Required: true, Placeholder: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"}, {Key: "client-secret", Type: "secret", Required: true},
		{Key: "from", Type: "text", Required: true, Placeholder: "alerts@example.com"}, {Key: "to", Type: "email-list", Required: true, Placeholder: "ops@example.com,oncall@example.com"},
		{Key: "endpoint", Type: "url", Default: "https://graph.microsoft.com"}, {Key: "login", Type: "url", Default: "https://login.microsoftonline.com"}, tplField}},
}

func init() { nativeKinds = append(nativeKinds, mailAPIKinds...) }

func isMailAPIKind(kind string) bool { return kind == "gmail-api" || kind == "msgraph-mail" }

type cachedToken struct {
	value   string
	expires time.Time
}

var tokenCache = struct {
	sync.Mutex
	m map[string]cachedToken
}{m: map[string]cachedToken{}}

// tokenKey names one set of credentials without keeping them in the clear.
func tokenKey(ch Channel) string {
	h := sha256.New()
	for _, k := range []string{"token-url", "login", "tenant", "client-id", "client-secret", "refresh-token"} {
		h.Write([]byte(ch.Opts[k] + "\x00"))
	}
	return ch.Kind + ":" + hex.EncodeToString(h.Sum(nil))
}

func (s *Sender) sendMailAPI(ctx context.Context, ch Channel, m *Message) error {
	o := ch.Opts
	from, err := mail.ParseAddress(o["from"])
	if err != nil {
		return &failure{msg: "invalid from address", permanent: true}
	}
	to, err := mail.ParseAddressList(o["to"])
	if err != nil || len(to) == 0 {
		return &failure{msg: "invalid to addresses", permanent: true}
	}
	// An access token the service no longer takes is dropped once and asked for again.
	for try := 0; ; try++ {
		tok, err := s.accessToken(ctx, ch)
		if err != nil {
			return err
		}
		err = s.postMail(ctx, ch, tok, from, to, m)
		var f *failure
		if try == 0 && errors.As(err, &f) && f.unauthorized {
			tokenCache.Lock()
			delete(tokenCache.m, tokenKey(ch))
			tokenCache.Unlock()
			continue
		}
		return err
	}
}

func (s *Sender) accessToken(ctx context.Context, ch Channel) (string, error) {
	key := tokenKey(ch)
	tokenCache.Lock()
	t, ok := tokenCache.m[key]
	tokenCache.Unlock()
	if ok && !s.noTokenCache && time.Now().Before(t.expires) {
		return t.value, nil
	}
	o := ch.Opts
	form := url.Values{"client_id": {o["client-id"]}, "client_secret": {o["client-secret"]}}
	var endpoint string
	if ch.Kind == "gmail-api" {
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", o["refresh-token"])
		endpoint = optOr(o, "token-url", "https://oauth2.googleapis.com/token")
	} else {
		form.Set("grant_type", "client_credentials")
		form.Set("scope", "https://graph.microsoft.com/.default")
		endpoint = strings.TrimRight(optOr(o, "login", "https://login.microsoftonline.com"), "/") + "/" + url.PathEscape(o["tenant"]) + "/oauth2/v2.0/token"
	}
	status, h, body, err := s.call(ctx, http.MethodPost, endpoint, "", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	var r struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &r)
	if status/100 == 2 && r.AccessToken != "" {
		ttl := time.Duration(r.ExpiresIn) * time.Second
		if ttl <= 0 {
			ttl = 50 * time.Minute
		}
		if !s.noTokenCache {
			tokenCache.Lock()
			tokenCache.m[key] = cachedToken{r.AccessToken, time.Now().Add(max(ttl-time.Minute, 30*time.Second))}
			tokenCache.Unlock()
		}
		return r.AccessToken, nil
	}
	f := statusFailure(status, h, body)
	f.msg = "access token: " + f.msg
	if r.Error != "" {
		f.msg = fmt.Sprintf("access token: HTTP %d: %s", status, r.Error)
		if r.Description != "" {
			f.msg += " " + firstLine(r.Description)
		}
	}
	switch r.Error {
	case "invalid_grant":
		// A refresh token that was revoked, or expired: Google ends the
		// tokens of an app still in "testing" after 7 days.
		f.permanent = true
		f.msg = "access token: invalid_grant (the refresh token was revoked or has expired)"
	case "invalid_client", "unauthorized_client", "invalid_request", "invalid_scope", "unsupported_grant_type":
		f.permanent = true
	}
	return "", f
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return strings.TrimSpace(s)
}

func (s *Sender) postMail(ctx context.Context, ch Channel, token string, from *mail.Address, to []*mail.Address, m *Message) error {
	o := ch.Opts
	var endpoint string
	var payload []byte
	if ch.Kind == "gmail-api" {
		endpoint = strings.TrimRight(optOr(o, "endpoint", "https://gmail.googleapis.com"), "/") + "/gmail/v1/users/me/messages/send"
		payload, _ = json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(buildMail(from, to, o, m))})
	} else {
		title, body := textOf(o, m)
		type addr struct {
			EmailAddress struct {
				Address string `json:"address"`
			} `json:"emailAddress"`
		}
		var rcpt []addr
		for _, a := range to {
			var x addr
			x.EmailAddress.Address = a.Address
			rcpt = append(rcpt, x)
		}
		payload, _ = json.Marshal(map[string]any{
			"message": map[string]any{
				"subject":      strings.Join(strings.Fields(title), " "),
				"body":         map[string]string{"contentType": "Text", "content": body},
				"toRecipients": rcpt,
			},
			"saveToSentItems": false,
		})
		endpoint = strings.TrimRight(optOr(o, "endpoint", "https://graph.microsoft.com"), "/") + "/v1.0/users/" + url.PathEscape(from.Address) + "/sendMail"
	}
	status, h, body, err := s.call(ctx, http.MethodPost, endpoint, token, "application/json", payload)
	if err != nil {
		return err
	}
	if status == 200 || status == 202 {
		return nil
	}
	f := statusFailure(status, h, body)
	f.unauthorized = status == 401
	if status == 403 && quotaReply(body) {
		f.permanent = false // a sending limit ends by itself
	}
	return f
}

// quotaReply: Gmail answers 403 for a rate or daily limit as well as for a
// refusal; the limits are the ones that pass.
func quotaReply(body []byte) bool {
	b := strings.ToLower(string(body))
	for _, w := range []string{"ratelimitexceeded", "userratelimitexceeded", "dailylimitexceeded", "quotaexceeded"} {
		if strings.Contains(b, w) {
			return true
		}
	}
	return false
}

// call makes one request and returns what came back; a service that cannot
// be reached is an error that is not final.
func (s *Sender) call(ctx context.Context, method, endpoint, bearer, contentType string, payload []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, nil, &failure{msg: "bad address: " + endpoint, permanent: true}
	}
	req.Header.Set("Content-Type", contentType)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return 0, nil, nil, unreached(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, respCap))
	return resp.StatusCode, resp.Header, body, nil
}
