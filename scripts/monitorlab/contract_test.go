package monitorlab

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/keywords"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

func TestMonitorVectors(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires python3")
	}
	raw, err := exec.Command(python, "-B", "cases.py").Output()
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		ID, Text, Type string
		Valid          bool
	}
	if err = json.Unmarshal(raw, &vs); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, v := range vs {
		if seen[v.ID] {
			t.Fatal("duplicate", v.ID)
		}
		seen[v.ID] = true
		t.Run(v.ID, func(t *testing.T) {
			_, cfg, ds := config.Load("lab.conf", []byte(v.Text), config.Options{ValidateMonitor: app.ValidateMonitor, ValidateTargets: app.ValidateTargets})
			if config.HasErrors(ds) == v.Valid {
				t.Fatalf("expected valid=%v got %v", v.Valid, ds)
			}
			if v.Valid {
				m := cfg.FindMonitor("qa-case")
				if m == nil || m.Written != v.Type {
					t.Fatalf("missing %s", v.Type)
				}
			}
		})
	}
	for _, typ := range config.MonitorTypes() {
		for _, k := range append(probe.OptionsFor(typ), "parent", "handler") {
			if !seen[typ+".opt."+k] {
				t.Errorf("missing %s.%s", typ, k)
			}
		}
	}
	for _, e := range keywords.All() {
		for _, name := range append([]string{e.Keyword}, e.Aliases...) {
			if !seen["UDP.keyword."+name] {
				t.Errorf("missing UDP keyword %s", name)
			}
		}
	}
}

func TestStateConfiguration(t *testing.T) {
	data, err := os.ReadFile("states.conf.example")
	if err != nil {
		t.Fatal(err)
	}
	_, cfg, ds := config.Load("monitors.conf", append([]byte("$FILE revision=1\nqa-log IN CHANNEL log\ndefault IN POLICY chain=qa-log\n"), data...), config.Options{ValidateMonitor: app.ValidateMonitor})
	if config.HasErrors(ds) {
		t.Fatal(ds)
	}
	if len(cfg.Monitors) != 5 || cfg.FindMonitor("qa-any").MembersNeed != 1 || cfg.FindMonitor("qa-all").MembersNeed != 2 {
		t.Fatal("wrong state fixtures")
	}
}
