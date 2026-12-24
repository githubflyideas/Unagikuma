package notify

import (
	"errors"
	"strings"
	"testing"
)

// A preset channel is stored as kind webhook with preset= in its options;
// the preview must accept that form exactly as the form's webhook:<name>
// kind, and validate against the preset's own fields — not fill in the
// custom webhook's url and then call it unknown.
func TestPreviewRequestPresetStoredForm(t *testing.T) {
	for _, k := range Kinds() {
		name, ok := strings.CutPrefix(k.Kind, "webhook:")
		if !ok {
			continue
		}
		pv, err := PreviewRequest("webhook", map[string]string{"preset": name}, "en", "host1")
		if err != nil || pv.Method == "" || pv.URL == "" {
			t.Errorf("%s stored form: %v %+v", name, err, pv)
		}
	}
	pv, err := PreviewRequest("webhook", map[string]string{"preset": "jsm", "api-key": "JSMKEY-SECRET"}, "en", "host1")
	if err != nil || pv.Method != "POST" || !strings.Contains(pv.URL, "api.atlassian.com/jsm/ops/integration/v2/alerts") {
		t.Fatalf("jsm stored form: %v %+v", err, pv)
	}
	if strings.Contains(pv.URL+pv.Body, "JSMKEY-SECRET") {
		t.Errorf("jsm preview shows the key: %s %s", pv.URL, pv.Body)
	}
}

// Every kind that sends an HTTP request shows it for an example problem,
// from an empty form as well, and never shows a credential.
func TestPreviewRequestEveryKind(t *testing.T) {
	const secret = "S3cretValue123456"
	for _, k := range Kinds() {
		pv, err := PreviewRequest(k.Kind, map[string]string{}, "zh", "host1")
		if errors.Is(err, ErrNoHTTP) {
			if k.Kind != "email" && k.Kind != "log" && k.Kind != "group" {
				t.Errorf("%s: no request", k.Kind)
			}
			continue
		}
		if err != nil || pv.Method == "" || pv.URL == "" {
			t.Errorf("%s: %v %+v", k.Kind, err, pv)
			continue
		}
		// With a real credential typed in, it is masked everywhere.
		o := map[string]string{}
		for _, f := range k.Fields {
			if f.Type == "secret" {
				o[f.Key] = secret
				if f.Key == "url" {
					o[f.Key] = "https://hooks.example.com/" + secret
				}
			}
		}
		if len(o) == 0 {
			continue
		}
		pv, err = PreviewRequest(k.Kind, o, "en", "host1")
		if err != nil {
			t.Errorf("%s with secrets: %v", k.Kind, err)
			continue
		}
		all := pv.URL + pv.Body
		for _, h := range pv.Headers {
			all += h[1]
		}
		if strings.Contains(all, secret) {
			t.Errorf("%s shows the secret: %s %v %s", k.Kind, pv.URL, pv.Headers, pv.Body)
		}
	}
}
