package server

import (
	"testing"
)

func TestRedactOpts(t *testing.T) {
	o := redactOpts(map[string]string{"bearer": "abc", "basic": "u:p", "interval": "30s"})
	if o["bearer"] != "***" || o["basic"] != "***" || o["interval"] != "30s" {
		t.Errorf("opts: %v", o)
	}
}
