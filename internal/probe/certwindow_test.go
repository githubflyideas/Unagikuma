package probe

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// lifeServer serves HTTPS with a certificate that is valid for life days
// in all and for left more days.
func lifeServer(t *testing.T, life, left float64) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	day := func(d float64) time.Duration { return time.Duration(d * 24 * float64(time.Hour)) }
	end := time.Now().Add(day(left))
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: end.Add(-day(life)), NotAfter: end, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

// The installation's thresholds are meant for certificates of a year. One
// that lives 90 days is renewed when a third of its life is left (what
// Let's Encrypt asks of its clients, and what they do), so a threshold of
// 62 days would call a healthy, renewed certificate degraded for a third
// of the time, and one of 47 days always. Where the monitor says nothing,
// the warning therefore starts at a quarter of the certificate's life at
// the latest and the failure at an eighth: after the renewal was due, and
// early enough to act. What the monitor says itself is taken as it stands.
func TestCertThresholdsFollowTheLifeOfTheCertificate(t *testing.T) {
	both := []string{"cert-days", "cert-critical-days"}
	for _, c := range []struct {
		life, left float64
		defaulted  []string
		want       string
	}{
		{398, 63, both, "ok"}, {398, 61, both, "degraded"}, {398, 6.5, both, "down"},
		{90, 40, both, "ok"}, {90, 30, both, "ok"}, {90, 23, both, "ok"}, {90, 22, both, "degraded"}, {90, 6.5, both, "down"},
		{47, 40, both, "ok"}, {47, 12, both, "ok"}, {47, 11, both, "degraded"}, {47, 6.5, both, "degraded"}, {47, 5.5, both, "down"},
		{6.6, 3, both, "ok"}, {6.6, 1.5, both, "degraded"}, {6.6, .7, both, "down"},
		// Written on the monitor: as it stands, each threshold for itself.
		{90, 40, nil, "degraded"}, {47, 6.5, nil, "down"},
		{90, 40, []string{"cert-critical-days"}, "degraded"}, {47, 6.5, []string{"cert-critical-days"}, "degraded"},
		{90, 40, []string{"cert-days"}, "ok"}, {47, 6.5, []string{"cert-days"}, "down"},
	} {
		url := lifeServer(t, c.life, c.left)
		host := strings.TrimPrefix(url, "https://")
		opts := func(more ...string) map[string]string {
			o := map[string]string{"insecure": "yes", "cert-days": "62", "cert-critical-days": "7"}
			for _, k := range more {
				o[k] = "yes"
			}
			return o
		}
		for _, s := range []Spec{{Type: "HTTP", Target: url, Opts: opts(), Defaulted: c.defaulted}, {Type: "TCP", Target: host, Opts: opts("tls"), Defaulted: c.defaulted}} {
			r := run(t, s)
			got := "ok"
			switch {
			case r.Vote != VoteOK:
				got = "down"
			case r.Degraded:
				got = "degraded"
			}
			if got != c.want {
				t.Errorf("%s, %v of %v days left, defaults %v: %s (%s), want %s", s.Type, c.left, c.life, c.defaulted, got, r.Detail, c.want)
			}
			if w := r.Metrics["cert.warn"]; !strings.Contains(strings.Join(c.defaulted, ","), "cert-days") && w != 62 {
				t.Errorf("%s: the window of the monitor is %v days, want 62", s.Type, w)
			}
		}
	}
}

// A certificate can claim any dates: one that ends before it begins, or
// after ten thousand years, neither breaks the thresholds nor lifts them.
func TestCertThresholdsOfOddDates(t *testing.T) {
	leaf := func(life, left time.Duration) *x509.Certificate {
		end := time.Now().Add(left)
		return &x509.Certificate{NotBefore: end.Add(-life), NotAfter: end}
	}
	o := opts{"cert-days": "62", "cert-critical-days": "7"}
	day := 24 * time.Hour
	for _, c := range []struct {
		leaf       *x509.Certificate
		warn, crit float64
	}{
		{leaf(-10*day, 30*day), 62, 7},
		{&x509.Certificate{NotAfter: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}, 62, 7},
		{leaf(365*day, 30*day), 62, 7},
	} {
		s := Spec{Opts: o, Defaulted: []string{"cert-days", "cert-critical-days"}}
		if warn, crit := certWindow(s, c.leaf); warn != c.warn || crit != c.crit {
			t.Errorf("%v to %v: %v and %v days, want %v and %v", c.leaf.NotBefore, c.leaf.NotAfter, warn, crit, c.warn, c.crit)
		}
	}
}
