package app

import "testing"

func TestCheckHeartbeatURLScheme(t *testing.T) {
	for _, ok := range []string{"", "http://example.com/hb", "https://example.com:8443/push?ok=1"} {
		if err := checkHeartbeatSetting("heartbeat_url", ok); err != nil {
			t.Errorf("checkHeartbeatSetting(heartbeat_url, %q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"ftp://invalid.example/", "javascript:alert(1)", "http://", "not-a-url"} {
		if err := checkHeartbeatSetting("heartbeat_url", bad); err == nil {
			t.Errorf("checkHeartbeatSetting(heartbeat_url, %q) = nil, want error", bad)
		}
	}
}
