package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Verify checks, without sending a message to anyone, that a channel can
// still sign in: an access token can still be had, the bot or webhook still
// exists, the mail server still takes the login. A token that expires, a
// password that was changed or a webhook that was deleted shows now rather
// than when an alert needs the channel. checked is false for a kind that has
// no way to be asked without sending.
func (s *Sender) Verify(ctx context.Context, ch Channel) (checked bool, err error) {
	defer func() {
		if v := recover(); v != nil {
			checked, err = true, fmt.Errorf("internal error: %v", v)
		}
		if err != nil {
			err = errors.New(scrub(err.Error(), secretsOf(ch)))
		}
	}()
	if err := ValidateChannel(ch.Kind, ch.Opts); err != nil {
		return true, err
	}
	s, err = s.withNetwork(ch)
	if err != nil {
		return true, err
	}
	o := ch.Opts
	switch ch.Kind {
	case "gmail-api", "msgraph-mail":
		s2 := *s
		s2.noTokenCache = true // ask the provider now, not the kept token
		_, err := s2.accessToken(ctx, ch)
		return true, err
	case "telegram":
		api := strings.TrimRight(optOr(o, "api", "https://api.telegram.org"), "/")
		status, h, body, err := s.call(ctx, http.MethodGet, api+"/bot"+o["token"]+"/getMe", "", "application/json", nil)
		if err != nil {
			return true, err
		}
		var r struct{ OK bool }
		if status/100 == 2 && json.Unmarshal(body, &r) == nil && r.OK {
			return true, nil
		}
		return true, statusFailure(status, h, body)
	case "discord":
		// Reading a webhook's address returns it, if it still exists.
		status, h, body, err := s.call(ctx, http.MethodGet, o["url"], "", "application/json", nil)
		if err != nil {
			return true, err
		}
		if status/100 == 2 {
			return true, nil
		}
		return true, statusFailure(status, h, body)
	case "twilio-sms", "twilio-voice":
		u := strings.TrimRight(optOr(o, "api", "https://api.twilio.com"), "/") + "/2010-04-01/Accounts/" + url.PathEscape(o["account-sid"]) + ".json"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return true, err
		}
		req.SetBasicAuth(o["account-sid"], o["auth-token"])
		var out struct {
			Status  string `json:"status"`
			Message string `json:"message"`
		}
		if err := s.doJSON(req, &out); err != nil {
			return true, err
		}
		if out.Status != "" && out.Status != "active" {
			return true, fmt.Errorf("twilio account is %s", out.Status)
		}
		return true, nil
	case "email":
		if strings.EqualFold(o["via"], "sendmail") {
			return false, nil
		}
		c, closeAll, err := smtpConnect(ctx, o)
		if err != nil {
			return true, err
		}
		_ = c.Quit()
		closeAll()
		return true, nil
	}
	return false, nil
}
