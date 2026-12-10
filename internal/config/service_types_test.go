package config

import (
	"strings"
	"testing"
)

func TestGameServerTypes(t *testing.T) {
	src := "@ IN SOA unagikuma. admin.localhost. ( 2026102801 1m 15s 5s 2 )\n" +
		"mc IN MINECRAFT mc.example.net\n" +
		"st IN STEAM game.example.net\n" +
		"st2 IN STEAM game.example.net:27016\n"
	_, cfg, diags := Load("monitors.conf", []byte(src), Options{})
	if HasErrors(diags) {
		t.Fatalf("%v", diags)
	}
	mc, st, st2 := cfg.FindMonitor("mc"), cfg.FindMonitor("st"), cfg.FindMonitor("st2")
	if mc.Type != "TCP" || mc.Target != "mc.example.net:25565" || mc.Opts["proto"] != "minecraft" {
		t.Errorf("MINECRAFT = %s %s %v", mc.Type, mc.Target, mc.Opts)
	}
	if st.Type != "UDP" || st.Opts["template"] != "a2s" || st.Target != "game.example.net:27015" || st.UDP.Template != "a2s" {
		t.Errorf("STEAM = %s %s %v %+v", st.Type, st.Target, st.Opts, st.UDP)
	}
	if st2.Target != "game.example.net:27016" || st2.UDP.Template != "a2s" {
		t.Errorf("STEAM with a port = %s %+v", st2.Target, st2.UDP)
	}
}

func TestSFTPType(t *testing.T) {
	fp := "SHA256:" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	src := "@ IN SOA unagikuma. admin.localhost. ( 2026102801 1m 15s 5s 2 )\n" +
		"f IN SFTP files.example.net user=u password=${secret:P} fingerprint=" + fp + "\n"
	_, cfg, diags := Load("monitors.conf", []byte(src), Options{})
	for _, d := range diags {
		if d.Severity == "error" && !strings.Contains(d.Msg, "secret") {
			t.Fatalf("%v", diags)
		}
	}
	if m := cfg.FindMonitor("f"); m == nil || m.Type != "TCP" || m.Target != "files.example.net:22" || m.Opts["proto"] != "sftp" {
		t.Errorf("SFTP = %+v", m)
	}
}
