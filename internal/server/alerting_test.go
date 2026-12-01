package server

import "testing"

// "No alert channel: nothing is sent" is shown only when nothing is: a
// monitor whose own policy has channels (as an import from Uptime Kuma
// makes them, with no default policy) does alert.
func TestAlertingConfiguredCountsMonitorPolicies(t *testing.T) {
	alerting := func(bind string) bool {
		e := newEnv(t, bind, nil)
		e.setup()
		var ov struct {
			Alerting bool `json:"alerting_configured"`
		}
		if c := e.do("GET", "/api/v1/overview", nil, &ov); c != 200 {
			t.Fatalf("overview: %d", c)
		}
		return ov.Alerting
	}
	const head = "$FILE revision=2026110901 interval=1h\n$SET engine.first-round-delay=0s suspend.recheck-spread=0s\n"
	if alerting(head + "a IN TCP 10.0.0.1:22\n") {
		t.Fatal("no channel anywhere, yet alerting")
	}
	if !alerting(head + "hook IN CHANNEL log\nnotify-hook IN POLICY chain=hook mode=all\na IN TCP 10.0.0.1:22 policy=notify-hook\n") {
		t.Fatal("a monitor with its own policy and a channel is not counted")
	}
	if alerting(head + "hook IN CHANNEL log\nnotify-hook IN POLICY chain=hook mode=all\na IN TCP 10.0.0.1:22\n") {
		t.Fatal("a policy no monitor uses was counted")
	}
}
