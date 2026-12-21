package postmortem_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/notify"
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

// The recorded story around an incident holds more than the monitor's
// address: a configuration change in the lead-up, the decision ledger,
// delivery receipts, acknowledgement comments and system events can all
// carry credentials. None of them belong in a report made to be passed
// on, whichever records the reader may see.
func TestReportHoldsNoCredentialOfTheRecordedStory(t *testing.T) {
	now := t0.Add(-20 * time.Hour)
	st, err := store.Open(t.TempDir(), store.Options{Now: func() time.Time { return now }, CommitInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// The evening before: the monitor and a channel are changed. The
	// audit entry holds both records as written, credentials and all.
	_ = st.Audit(store.AuditEntry{Actor: "alice", Action: "config.apply", Target: "monitors.conf",
		Detail: map[string]any{
			"message": "changed token=MSGSEKRET",
			"check":   "https://api.example.com/v1?access_token=CHECKSEKRET",
			"source":  "https://example.com/list?token=SOURCESEKRET",
			"error":   "failed token=ERRORSEKRET",
			"text":    "note token=TEXTSEKRET",
			"client":  map[string]any{"session": "SESSIONSEKRET", "ua": "browser"},
			"diff": []map[string]string{
				{"record": "api", "type": "monitor", "kind": "changed",
					"before": "api HTTP https://api.example.com/v1?access_token=CONFIGURLSEKRET body={\"password\":\"BODYSEKRET\"} header.X-Key=HDRSEKRET",
					"after":  "api HTTP https://api.example.com/v1?access_token=CONFIGURLSEKRET body={\"password\":\"BODYSEKRET\"} header.X-Key=HDRSEKRET"},
				{"record": "slack", "type": "channel", "kind": "changed",
					"before": "slack https://hooks.example.com/services/CHANSEKRET",
					"after":  "slack https://hooks.example.com/services/CHANSEKRET"},
			},
		}})
	now = t0.Add(10 * time.Minute)
	inc := &engine.Incident{Monitor: "api", Kind: "normal", Policy: "default", Reason: "http_status",
		Title:  "API token=TITLESEKRET",
		Detail: "GET https://admin:S3cr3tPw-9f3a@api.example.com/v1?token=TOKEN-ABC123-zz returned 500",
		State:  engine.IncidentState{OpenedAt: t0.Add(time.Minute), HardAt: t0.Add(time.Minute), ResolvedAt: t0.Add(4 * time.Minute)}}
	if err := st.SaveIncident(inc); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAck(inc.ID, store.AckRecord{At: t0.Add(2 * time.Minute), By: "ops", Via: "web",
		Action: "ack", Comment: "looking, token=ACKSEKRET"}); err != nil {
		t.Fatal(err)
	}
	st.Decision(engine.Decision{At: t0.Add(time.Minute), IncidentID: inc.ID, IntentID: "i1", Monitor: "api",
		Kind: "PROBLEM", Step: engine.LedQueued, Class: engine.ClassBusiness,
		Evidence: map[string]any{
			"reason":   "http_status",
			"detail":   "token=EVIDSEKRET",
			"password": "EVIDPWSEKRET",
			"nested":   []any{map[string]any{"note": "token=NESTSEKRET"}},
		},
		Note: "queued token=NOTESEKRET", Recipients: []string{"ops"}})
	st.Decision(engine.Decision{At: t0.Add(time.Minute + 2*time.Second), IncidentID: inc.ID, IntentID: "i1",
		Monitor: "api", Kind: "PROBLEM", Step: engine.LedSent, Recipients: []string{"ops"},
		Receipts: []notify.Attempt{{Channel: "ops", OK: false, Status: 500,
			Error:    "refused token=RECEIPTSEKRET",
			Response: `{"password":"RESPSEKRET"}`,
			Bounces:  []notify.Bounce{{Address: "ops@example.com", Reason: "unknown token=BOUNCESEKRET"}}}}})
	st.Delivery(engine.DeliveryRecord{IntentID: "i1", IncidentID: inc.ID, Kind: "PROBLEM", Seq: 1,
		At: t0.Add(time.Minute + 2*time.Second), OK: false,
		Attempts: []notify.Attempt{{Channel: "ops", OK: false,
			Error: "refused token=DELIVSEKRET", Response: `{"token":"DELIVRESPSEKRET"}`}}})
	st.Event(engine.Event{At: t0.Add(2 * time.Minute), Type: engine.EventSystem,
		Message: "restarted token=LIVESEKRET", Data: map[string]any{"msg": "restarted"}})
	st.Flush()

	cov := postmortem.Coverage{Known: true, Type: "HTTP",
		Target: "https://admin:S3cr3tPw-9f3a@api.example.com/v1?token=TOKEN-ABC123-zz",
		Depth:  "L3", Interval: 30 * time.Second, Attempts: 2, Timeout: 10 * time.Second}
	secrets := []string{
		"S3cr3tPw-9f3a", "TOKEN-ABC123-zz", "TITLESEKRET", "ACKSEKRET",
		"EVIDSEKRET", "EVIDPWSEKRET", "NESTSEKRET", "NOTESEKRET",
		"RECEIPTSEKRET", "RESPSEKRET", "BOUNCESEKRET", "DELIVSEKRET",
		"DELIVRESPSEKRET", "LIVESEKRET", "MSGSEKRET", "CHECKSEKRET",
		"SOURCESEKRET", "ERRORSEKRET", "TEXTSEKRET", "SESSIONSEKRET",
		"CONFIGURLSEKRET", "BODYSEKRET", "HDRSEKRET", "CHANSEKRET",
	}
	for _, own := range []bool{false, true} {
		rep, err := postmortem.Build(st, inc.ID, postmortem.Options{
			Lang: "en", Location: time.UTC, Now: now, Coverage: cov, OwnChangesOnly: own})
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Changes) != 1 {
			t.Fatalf("own=%v: changes %d, want the lead-up entry kept", own, len(rep.Changes))
		}
		for _, format := range postmortem.Formats {
			var b bytes.Buffer
			if err := rep.Write(&b, format); err != nil {
				t.Fatal(err)
			}
			for _, secret := range secrets {
				if strings.Contains(b.String(), secret) {
					t.Errorf("own=%v %s report holds %q", own, format, secret)
				}
			}
			if !strings.Contains(b.String(), "api.example.com/v1") {
				t.Errorf("own=%v %s report lost the address too", own, format)
			}
			if !strings.Contains(b.String(), "alice") {
				t.Errorf("own=%v %s report lost who changed the configuration", own, format)
			}
		}
	}
}
