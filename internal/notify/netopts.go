package notify

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// Network options of a channel that sends over HTTP: a proxy to go through,
// a CA file of its own (a private CA the service's certificate comes from),
// or no certificate check at all. They go beside the channel's own options,
// as proxy= and insecure= do on a monitor.

var networkFields = []Field{
	{Key: "proxy", Type: "text", Placeholder: "http://proxy.example.com:3128 | socks5://… | env"},
	{Key: "ca-file", Type: "text", Placeholder: "/etc/ssl/company-ca.pem"},
	{Key: "insecure", Type: "select", Options: []string{"no", "yes"}},
}

// hasNetworkOptions: the kinds that send over HTTP. E-mail speaks SMTP, the
// log and a group send nothing themselves.
func hasNetworkOptions(kind string) bool {
	return kind != "email" && kind != "log" && kind != "group"
}

func isNetworkKey(k string) bool { return k == "proxy" || k == "ca-file" || k == "insecure" }

func yes(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "on", "1":
		return true
	}
	return false
}

func validateNetwork(o map[string]string) error {
	if p := strings.TrimSpace(o["proxy"]); p != "" && p != "env" {
		u, err := url.Parse(p)
		if err != nil || u.Host == "" {
			return errors.New("proxy must be a URL like http://proxy:3128, or env")
		}
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return errors.New("proxy must start with http://, https://, socks5:// or socks5h://")
		}
	}
	if v := strings.TrimSpace(o["insecure"]); v != "" {
		switch strings.ToLower(v) {
		case "yes", "no", "true", "false", "on", "off", "1", "0":
		default:
			return errors.New("insecure is yes or no")
		}
	}
	return nil
}

var transports sync.Map // key → *http.Transport

// withNetwork is the sender a channel uses: the same one unless the channel
// sets a proxy, a CA file or insecure=yes. The transport made for such a
// channel is kept, so its connections are reused.
func (s *Sender) withNetwork(ch Channel) (*Sender, error) {
	o := ch.Opts
	proxy, ca, insecure := strings.TrimSpace(o["proxy"]), strings.TrimSpace(o["ca-file"]), yes(o["insecure"])
	if !hasNetworkOptions(ch.Kind) || (proxy == "" && ca == "" && !insecure) {
		return s, nil
	}
	var base *http.Transport
	var client http.Client
	switch {
	case s.Client == nil:
		base = &http.Transport{ForceAttemptHTTP2: true}
	default:
		tr, ok := s.Client.Transport.(*http.Transport)
		if !ok {
			return s, nil // a transport of someone else's (a test's): left as it is
		}
		base, client = tr, *s.Client
	}
	var pem []byte
	if ca != "" {
		var err error
		if pem, err = os.ReadFile(ca); err != nil {
			return nil, &failure{msg: "ca-file: cannot read " + ca, permanent: true}
		}
	}
	key := fmt.Sprintf("%p|%s|%v|%s|%x", base, proxy, insecure, ca, sha256.Sum256(pem))
	tr, ok := transports.Load(key)
	if !ok {
		t := base.Clone()
		t.ForceAttemptHTTP2 = true
		switch {
		case proxy == "env":
			t.Proxy = http.ProxyFromEnvironment
		case proxy != "":
			u, err := url.Parse(proxy)
			if err != nil || u.Host == "" {
				return nil, &failure{msg: "proxy is not a URL", permanent: true}
			}
			t.Proxy = http.ProxyURL(u)
		}
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if t.TLSClientConfig != nil {
			cfg = t.TLSClientConfig.Clone()
		}
		if pem != nil {
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, &failure{msg: "ca-file: no certificate in " + ca, permanent: true}
			}
			cfg.RootCAs = pool
		}
		cfg.InsecureSkipVerify = insecure //nolint:gosec // opt-in per channel
		t.TLSClientConfig = cfg
		tr, _ = transports.LoadOrStore(key, t)
	}
	client.Transport = tr.(*http.Transport)
	client.CheckRedirect = noRedirect
	s2 := *s
	s2.Client = &client
	return &s2, nil
}
