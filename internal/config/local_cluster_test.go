package config

import "testing"

// cluster= is an aim like the target: naming this machine or a metadata
// address there takes an administrator, and only then does the check dial
// without the local guard.
func TestClusterAddressesAreAnAim(t *testing.T) {
	for _, c := range []struct {
		cluster     string
		local, here bool
	}{
		{"10.0.0.12:9092,10.0.0.13:9092", false, false},
		{"10.0.0.12:9092, 127.0.0.1:9092", true, true},
		{"localhost:9092", true, true},
		{"[::1]:9092", true, true},
		{"169.254.169.254:80", true, false},
		{"", false, false},
	} {
		m := &Monitor{Type: "TCP", Target: "10.0.0.11:9092", Opts: map[string]string{"proto": "kafka", "cluster": c.cluster}}
		if AimsLocal(m) != c.local || AimsThisMachine(m) != c.here {
			t.Errorf("cluster=%q: local %v, this machine %v", c.cluster, AimsLocal(m), AimsThisMachine(m))
		}
	}
}
