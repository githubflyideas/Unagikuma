package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// monitorOptions lists, per monitor type, the options the monitor form
// offers.
func (s *Server) monitorOptions(w http.ResponseWriter, r *http.Request) (any, error) {
	out := map[string][]string{}
	for _, typ := range config.MonitorTypes() {
		keys := []string{}
		for _, o := range probe.OptionSpecs(typ) {
			keys = append(keys, o.Key)
		}
		out[typ] = keys
	}
	return out, nil
}

// monitorSchema describes every option of every monitor type (its kind,
// limits, choices, what it depends on) and what the installation uses
// where a monitor says nothing: what the monitor form is built from.
func (s *Server) monitorSchema(w http.ResponseWriter, r *http.Request) (any, error) {
	types := map[string][]probe.OptSpec{}
	for _, typ := range config.MonitorTypes() {
		types[typ] = probe.OptionSpecs(typ)
	}
	cfg := s.app.EffectiveConfig()
	d, ts := cfg.Defaults, cfg.Tunables
	return map[string]any{"types": types, "defaults": map[string]string{
		"interval": shortDur(d.Interval), "timeout": shortDur(d.Timeout), "retry": shortDur(d.Retry),
		"attempts": strconv.Itoa(d.Attempts), "recover-attempts": strconv.Itoa(ts.Int("engine.recover-attempts")),
		"cert-days": strconv.Itoa(ts.Int("probe.cert-warn-days")), "cert-critical-days": strconv.Itoa(ts.Int("probe.cert-critical-days")),
		"loss": strconv.Itoa(ts.Int("probe.ping-loss")) + "%", "grace": shortDur(ts.Duration("probe.push-grace")),
	}}, nil
}

// shortDur writes a time as people do in the file: 5m, not 5m0s.
func shortDur(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
