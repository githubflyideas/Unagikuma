package postmortem_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/postmortem"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// A report is made to be passed on: the password and token of the monitor's
// address are not in it, in any of its formats.
func TestReportHoldsNoCredentialOfTheMonitor(t *testing.T) {
	now := t0.Add(10 * time.Minute)
	st, err := store.Open(t.TempDir(), store.Options{Now: func() time.Time { return now }, CommitInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	inc := &engine.Incident{Monitor: "api", Kind: "normal", Policy: "default", Reason: "http_status", Title: "API",
		Detail: "GET https://admin:S3cr3tPw-9f3a@api.example.com/v1?token=TOKEN-ABC123-zz returned 500",
		State:  engine.IncidentState{OpenedAt: t0.Add(time.Minute), HardAt: t0.Add(time.Minute), ResolvedAt: t0.Add(4 * time.Minute)}}
	if err := st.SaveIncident(inc); err != nil {
		t.Fatal(err)
	}
	cov := postmortem.Coverage{Known: true, Type: "HTTP", Target: "https://admin:S3cr3tPw-9f3a@api.example.com/v1?token=TOKEN-ABC123-zz", Depth: "L3", Interval: 30 * time.Second, Attempts: 2, Timeout: 10 * time.Second}
	rep, err := postmortem.Build(st, inc.ID, postmortem.Options{Lang: "en", Location: time.UTC, Now: now, Coverage: cov})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range postmortem.Formats {
		var b bytes.Buffer
		if err := rep.Write(&b, format); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"S3cr3tPw-9f3a", "TOKEN-ABC123-zz"} {
			if strings.Contains(b.String(), secret) {
				t.Errorf("%s report holds %q", format, secret)
			}
		}
		if !strings.Contains(b.String(), "api.example.com/v1") {
			t.Errorf("%s report lost the address too", format)
		}
	}
}
