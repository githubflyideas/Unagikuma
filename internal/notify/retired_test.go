package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A service that is gone, or has a published last day, is not offered any
// more. A file that still names it is told so, with what to use instead,
// and nothing is sent.
func TestRetiredChannelsAreNotOffered(t *testing.T) {
	for name, want := range map[string]string{"opsgenie": "Jira Service Management", "lunasea": "30 April 2025", "pushdeer": "serverchan"} {
		for _, k := range Kinds() {
			if k.Kind == "webhook:"+name {
				t.Errorf("%s is still offered", name)
			}
		}
		opts := map[string]string{"preset": name, "api-key": "k", "to": "user/x", "region": "eu"}
		err := ValidateChannel("webhook", opts)
		if err == nil || !strings.Contains(err.Error(), "no longer supported") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if !IsRetired(err) || !OnlyWarns(err) {
			t.Errorf("%s: a loader cannot tell this from a mistake", name)
		}

		hit := false
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
		s := &Sender{Client: &http.Client{Transport: rewrite{srv.URL}}}
		a := s.Send(context.Background(), Channel{Name: "old", Kind: "webhook", Opts: opts}, problem())
		srv.Close()
		if a.OK || hit {
			t.Errorf("%s: sent=%v ok=%v", name, hit, a.OK)
		}
		if !a.Permanent || a.Cause != CauseRetired {
			t.Errorf("%s: permanent=%v cause=%q: a retry changes nothing", name, a.Permanent, a.Cause)
		}
	}
	if err := ValidateChannel("webhook", map[string]string{"preset": "no-such"}); err == nil || IsRetired(err) || OnlyWarns(err) {
		t.Errorf("an unknown preset: %v", err)
	}
}
