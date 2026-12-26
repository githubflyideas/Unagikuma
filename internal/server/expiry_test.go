package server

import (
	"slices"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/engine"
)

// The overview lists what expires as each check judges it: a renewed
// certificate of 90 days is not in it, one the monitor watches 80 days
// ahead is, a monitor that turned its warning off is not until the
// certificate has expired, and a domain follows its own days=.
func TestExpiringSoonFollowsTheChecks(t *testing.T) {
	row := func(name string, m map[string]float64) engine.MonitorRow {
		return engine.MonitorRow{Name: name, Metrics: m}
	}
	cert := func(days, warn, crit float64) map[string]float64 {
		return map[string]float64{"cert.days": days, "cert.warn": warn, "cert.critical": crit}
	}
	domain := func(days, warn float64) map[string]float64 {
		return map[string]float64{"domain.days": days, "domain.warn": warn, "domain.critical": 7}
	}
	got := []string{}
	for _, x := range expiringSoon([]engine.MonitorRow{
		row("renewed", cert(60, 22.5, 7)), row("late", cert(20, 22.5, 7)), row("year", cert(61, 62, 7)),
		row("early", cert(75, 80, 7)), row("off", cert(3, 0, 0)), row("off-expired", cert(-1, 0, 0)),
		row("critical-only", cert(5, 0, 7)), row("domain", domain(50, 60)), row("domain-far", domain(29, 14)), row("none", nil),
	}) {
		got = append(got, x.Monitor)
	}
	if want := []string{"off-expired", "critical-only", "late", "domain", "year", "early"}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
}
