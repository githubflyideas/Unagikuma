package app

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// An installation whose file still names a service that is no longer
// supported keeps monitoring after an upgrade: the file loads with a
// warning that names the channel, and the other channels work.
func TestRetiredChannelDoesNotStopTheInstallation(t *testing.T) {
	const text = "@ IN SOA master. me.example.com. ( 2026102101 1m 15s 5s 3 )\n" +
		"old IN CHANNEL webhook preset=opsgenie api-key=k region=eu\n" +
		"wa IN CHANNEL webhook preset=callmebot api-key=k to=+34600000000,+34600000001\n" +
		"phone IN CHANNEL log\n" +
		"default IN POLICY chain=old,phone\n" +
		"web IN TCP 127.0.0.1:1\n"
	_, cfg, ds := config.Load("monitors.conf", []byte(text), config.Options{ValidateMonitor: ValidateMonitor, ValidateChannel: ValidateChannel, ChannelWarnings: ChannelWarnings})
	if config.HasErrors(ds) || cfg == nil {
		t.Fatalf("refused: %v", ds)
	}
	warned, one := false, false
	for _, d := range ds {
		one = one || (d.Code == "one_recipient" && d.Pos.Line == 3)
		warned = warned || (d.Code == "retired_channel" && d.Pos.Line == 2 && strings.Contains(d.Msg, "old: ") && strings.Contains(d.Msg, "Jira Service Management"))
	}
	if !one {
		t.Errorf("no warning about the second number: %v", ds)
	}
	if !warned {
		t.Errorf("no warning names the channel and its line: %v", ds)
	}

	a := newNodeApp(t, text)
	if b := a.Banner(); b != nil && b.Kind == "error" {
		t.Errorf("banner: %+v", b)
	}
	if a.EffectiveConfig().FindMonitor("web") == nil {
		t.Error("the monitor is not running")
	}
}
