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

// The first channel created joins the alert channels at creation, so
// alerts actually go to it; later channels and installations that
// already have channels are never rewired.
func TestFirstChannelJoinsAlertChannels(t *testing.T) {
	const head = "$FILE revision=2026110901 interval=1h\n$SET engine.first-round-delay=0s suspend.recheck-spread=0s\n"
	chain := func(e *env) []string {
		var ac struct {
			Channels []string `json:"channels"`
		}
		if c := e.do("GET", "/api/v1/alert_channels", nil, &ac); c != 200 {
			t.Fatalf("alert_channels: %d", c)
		}
		return ac.Channels
	}
	add := func(e *env, name string) bool {
		var r struct {
			Joined bool `json:"alert_joined"`
		}
		if c := e.do("POST", "/api/v1/channels", map[string]any{"name": name, "kind": "log", "opts": map[string]string{}}, &r); c != 200 {
			t.Fatalf("add channel %s: %d", name, c)
		}
		return r.Joined
	}

	e := newEnv(t, head+"a IN TCP 10.0.0.1:22\n", nil)
	e.setup()
	if !add(e, "hook") {
		t.Fatal("first channel did not report joining the alert channels")
	}
	if got := chain(e); len(got) != 1 || got[0] != "hook" {
		t.Fatalf("alert channels = %v, want [hook]", got)
	}
	if add(e, "second") {
		t.Fatal("second channel reported joining")
	}
	if got := chain(e); len(got) != 1 || got[0] != "hook" {
		t.Fatalf("alert channels after second = %v, want [hook]", got)
	}
	// Editing the first channel does not rewire anything either.
	if add(e, "hook") {
		t.Fatal("editing the first channel reported joining")
	}

	// An installation that already has a channel outside the chain is
	// left as its owner set it.
	e2 := newEnv(t, head+"hook IN CHANNEL log\na IN TCP 10.0.0.1:22\n", nil)
	e2.setup()
	if add(e2, "second") {
		t.Fatal("channel added beside an existing one reported joining")
	}
	if got := chain(e2); len(got) != 0 {
		t.Fatalf("alert channels = %v, want none (existing setup untouched)", got)
	}
}
