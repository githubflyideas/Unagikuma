package server

import (
	"strings"
	"testing"
)

func TestRedactConfig(t *testing.T) {
	in := "HTTP api https://bob:hunter2@x.example/p interval=30s bearer=abc123 basic=u:p token=${T}\nchannel hook kind=webhook url=https://h.example/x?token=zzz"
	out := redactConfig(in)
	for _, leak := range []string{"hunter2", "abc123", "u:p", "zzz"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q still in %q", leak, out)
		}
	}
	for _, keep := range []string{"interval=30s", "${T}", "x.example"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q lost from %q", keep, out)
		}
	}
	o := redactOpts(map[string]string{"bearer": "abc", "basic": "u:p", "interval": "30s"})
	if o["bearer"] != "***" || o["basic"] != "***" || o["interval"] != "30s" {
		t.Errorf("opts: %v", o)
	}
}
