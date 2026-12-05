package hostlist

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Auth says how to sign in to the source. It is used for one fetch and
// never kept.
type Auth struct {
	Kind     string `json:"kind"` // none, basic, bearer, header
	User     string `json:"user"`
	Password string `json:"password"`
	Token    string `json:"token"`
	Name     string `json:"name"`
	Value    string `json:"value"`
}

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Mask is the address as it may be shown or logged: where it points, not
// the path or query, which may be the secret of a one-time link.
func Mask(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/…"
}

// refused says whether a connection to ip is not allowed: this machine
// itself and the addresses cloud platforms keep their credentials at.
func refused(ip netip.Addr) bool {
	ip = ip.Unmap()
	switch {
	case ip.IsLoopback(), ip.IsUnspecified(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsMulticast():
		return true
	}
	for _, m := range []string{"100.100.100.200", "fd00:ec2::254"} {
		if ip == netip.MustParseAddr(m) {
			return true
		}
	}
	return false
}

func client() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || refused(ip) {
			return errors.New("this address is not allowed")
		}
		return nil
	}}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: d.DialContext, Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Fetch reads a list from a link. The errors never carry the link.
func Fetch(ctx context.Context, raw string, a Auth) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the address must be an http:// or https:// link")
	}
	if u.User != nil {
		return nil, errors.New("the address must not carry a user name or password: give them separately")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && refused(ip) {
		return nil, errors.New("this address is not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("the address is not valid")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "unagikuma-hostlist")
	switch a.Kind {
	case "", "none":
	case "basic":
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(a.User+":"+a.Password)))
	case "bearer":
		if strings.ContainsAny(a.Token, "\r\n") {
			return nil, errors.New("the token is not valid")
		}
		req.Header.Set("Authorization", "Bearer "+a.Token)
	case "header":
		if !headerName.MatchString(a.Name) || strings.ContainsAny(a.Value, "\r\n") {
			return nil, errors.New("the header is not valid")
		}
		req.Header.Set(a.Name, a.Value)
	default:
		return nil, errors.New("unknown way to sign in")
	}
	resp, err := client().Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
			return nil, errors.New("the source did not answer in time")
		case strings.Contains(err.Error(), "not allowed"):
			return nil, errors.New("this address is not allowed")
		}
		return nil, errors.New("could not reach the source")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return nil, errors.New("the source redirected: redirects are not followed")
		}
		return nil, fmt.Errorf("the source answered %d: the link may have expired or been removed", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, errors.New("the answer could not be read in time")
	}
	if len(b) > MaxBytes {
		return nil, fmt.Errorf("the list is larger than %d MB", MaxBytes>>20)
	}
	return b, nil
}
