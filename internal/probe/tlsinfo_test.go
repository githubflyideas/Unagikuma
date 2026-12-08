package probe

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// tlsCert makes a self-signed certificate for 127.0.0.1 with the given
// key; sig overrides the signature algorithm when set.
func tlsCert(t *testing.T, key any, sig x509.SignatureAlgorithm) tls.Certificate {
	t.Helper()
	var pub any
	switch k := key.(type) {
	case *rsa.PrivateKey:
		pub = &k.PublicKey
	case *ecdsa.PrivateKey:
		pub = &k.PublicKey
	case ed25519.PrivateKey:
		pub = k.Public()
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(30 * 24 * time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, SignatureAlgorithm: sig,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func rsaKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func ecKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// httpsServer serves HTTPS with the given server TLS settings.
func httpsServer(t *testing.T, cfg *tls.Config) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = cfg
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

func httpsCheck(t *testing.T, url string) Result {
	t.Helper()
	r := run(t, Spec{Type: "HTTP", Target: url, Opts: map[string]string{"insecure": "yes"}})
	want(t, r, VoteOK, ReasonOK)
	if r.TLS == nil {
		t.Fatalf("no TLS info: %+v", r)
	}
	return r
}

func TestTLSInfoPostQuantum(t *testing.T) {
	// Default settings both sides: the post-quantum hybrid group is
	// negotiated and reported as one plain fact.
	url := httpsServer(t, &tls.Config{Certificates: []tls.Certificate{tlsCert(t, ecKey(t), 0)}})
	r := httpsCheck(t, url)
	if r.TLS.Version != "TLS 1.3" || !r.TLS.PostQuantum || r.TLS.KeyExchange != "X25519MLKEM768" {
		t.Fatalf("tls: %+v", r.TLS)
	}
	if r.TLS.CertSignature != "ECDSA-SHA256" || r.TLS.CertKey != "ECDSA P-256" {
		t.Fatalf("cert: %+v", r.TLS)
	}
	if len(r.TLS.Weak) != 0 || r.Metrics["tls.version"] != 1.3 || r.Metrics["tls.post_quantum"] != 1 {
		t.Fatalf("weak/metrics: %+v %v", r.TLS.Weak, r.Metrics)
	}
	found := false
	for _, f := range r.Evidence.Decoded {
		if f.Name == "post-quantum key exchange" && f.Value == "yes" {
			found = true
		}
	}
	if !found {
		t.Fatalf("evidence lacks the post-quantum line: %+v", r.Evidence.Decoded)
	}
}

func TestTLSInfoClassical(t *testing.T) {
	// A server that only offers classical groups: no post-quantum line,
	// and its absence is not marked weak or degraded.
	url := httpsServer(t, &tls.Config{
		Certificates:     []tls.Certificate{tlsCert(t, rsaKey(t, 2048), 0)},
		CurvePreferences: []tls.CurveID{tls.X25519},
	})
	r := httpsCheck(t, url)
	if r.TLS.PostQuantum || r.TLS.KeyExchange != "X25519" || r.Degraded {
		t.Fatalf("tls: %+v degraded=%v", r.TLS, r.Degraded)
	}
	if r.TLS.CertSignature != "SHA256-RSA" || r.TLS.CertKey != "RSA 2048" || len(r.TLS.Weak) != 0 {
		t.Fatalf("cert: %+v", r.TLS)
	}
	if r.Metrics["tls.post_quantum"] != 0 {
		t.Fatalf("metrics: %v", r.Metrics)
	}
}

func TestTLSInfoTLS12(t *testing.T) {
	url := httpsServer(t, &tls.Config{
		Certificates: []tls.Certificate{tlsCert(t, ecKey(t), 0)},
		MaxVersion:   tls.VersionTLS12,
	})
	r := httpsCheck(t, url)
	if r.TLS.Version != "TLS 1.2" || r.Metrics["tls.version"] != 1.2 || len(r.TLS.Weak) != 0 {
		t.Fatalf("tls: %+v %v", r.TLS, r.Metrics)
	}
	if !strings.HasPrefix(r.TLS.CipherSuite, "TLS_ECDHE_") {
		t.Fatalf("cipher: %s", r.TLS.CipherSuite)
	}
}

func TestTLSInfoWeakCerts(t *testing.T) {
	// A small RSA key is marked, in the fields and the evidence.
	url := httpsServer(t, &tls.Config{Certificates: []tls.Certificate{tlsCert(t, rsaKey(t, 1024), 0)}})
	r := httpsCheck(t, url)
	if r.TLS.CertKey != "RSA 1024" || len(r.TLS.Weak) != 1 || r.TLS.Weak[0] != "small_key" {
		t.Fatalf("tls: %+v", r.TLS)
	}
	// A SHA1 signature is marked.
	url = httpsServer(t, &tls.Config{Certificates: []tls.Certificate{tlsCert(t, rsaKey(t, 2048), x509.SHA1WithRSA)}})
	r = httpsCheck(t, url)
	if r.TLS.CertSignature != "SHA1-RSA" || len(r.TLS.Weak) != 1 || r.TLS.Weak[0] != "weak_signature" {
		t.Fatalf("tls: %+v", r.TLS)
	}
	found := false
	for _, f := range r.Evidence.Decoded {
		if f.Name == "weak" && strings.Contains(f.Value, "SHA1-RSA") {
			found = true
		}
	}
	if !found {
		t.Fatalf("evidence lacks the weak line: %+v", r.Evidence.Decoded)
	}
}

func TestTLSInfoEd25519(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	url := httpsServer(t, &tls.Config{Certificates: []tls.Certificate{tlsCert(t, key, 0)}})
	r := httpsCheck(t, url)
	if r.TLS.CertSignature != "Ed25519" || r.TLS.CertKey != "Ed25519" || len(r.TLS.Weak) != 0 {
		t.Fatalf("tls: %+v", r.TLS)
	}
}

// The client does not lower itself to TLS 1.1 to look at an old server:
// such a server fails the handshake and the check says so. The weak
// marking for an old version is still pinned here, from the state a
// handshake would report.
func TestTLSInfoOldVersionMarked(t *testing.T) {
	info := tlsInfo(&tls.ConnectionState{Version: tls.VersionTLS11, CipherSuite: tls.TLS_RSA_WITH_AES_128_CBC_SHA})
	if info.Version != "TLS 1.1" || len(info.Weak) != 1 || info.Weak[0] != "old_tls" {
		t.Fatalf("info: %+v", info)
	}
	url := httpsServer(t, &tls.Config{
		Certificates: []tls.Certificate{tlsCert(t, rsaKey(t, 2048), 0)},
		MinVersion:   tls.VersionTLS10, MaxVersion: tls.VersionTLS11,
	})
	r := run(t, Spec{Type: "HTTP", Target: url, Opts: map[string]string{"insecure": "yes"}})
	want(t, r, VoteFail, ReasonTLS)
}

func TestTLSInfoTCP(t *testing.T) {
	cert := tlsCert(t, ecKey(t), 0)
	addr := serve(t, func(c net.Conn) {
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		if tc.Handshake() == nil {
			io.Copy(io.Discard, tc)
		}
	})
	r := run(t, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"tls": "yes", "insecure": "yes"}})
	want(t, r, VoteOK, ReasonOK)
	if r.TLS == nil || r.TLS.Version != "TLS 1.3" || r.TLS.CertKey != "ECDSA P-256" {
		t.Fatalf("tls: %+v", r.TLS)
	}
}

func TestTLSInfoPostgresSSL(t *testing.T) {
	cert := tlsCert(t, ecKey(t), 0)
	addr := serve(t, func(c net.Conn) {
		var req [8]byte
		if _, err := io.ReadFull(c, req[:]); err != nil {
			return
		}
		c.Write([]byte{'S'})
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		if tc.Handshake() != nil {
			return
		}
		br := bufio.NewReader(tc)
		var head [4]byte
		if _, err := io.ReadFull(br, head[:]); err != nil {
			return
		}
		io.CopyN(io.Discard, br, int64(binary.BigEndian.Uint32(head[:]))-4)
		// AuthenticationCleartextPassword: no credentials were given,
		// so this already proves PostgreSQL answers.
		msg := []byte{'R', 0, 0, 0, 8, 0, 0, 0, 3}
		tc.Write(msg)
		io.Copy(io.Discard, tc)
	})
	r := run(t, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"proto": "postgres", "ssl": "yes", "insecure": "yes"}})
	want(t, r, VoteOK, ReasonProtoReject)
	if r.TLS == nil || r.TLS.Version != "TLS 1.3" {
		t.Fatalf("tls: %+v", r.TLS)
	}
}

func TestTLSInfoMySQLSSL(t *testing.T) {
	cert := tlsCert(t, rsaKey(t, 2048), 0)
	addr := serve(t, func(c net.Conn) {
		salt := []byte("abcdefghijklmnopqrst")
		g := []byte{10}
		g = append(g, "8.4.2\x00"...)
		g = append(g, 1, 0, 0, 0)
		g = append(g, salt[:8]...)
		g = append(g, 0)
		caps := uint32(myProtocol41 | mySecureConn | myPluginAuth | myLongPassword | mySSL)
		g = binary.LittleEndian.AppendUint16(g, uint16(caps))
		g = append(g, 45, 2, 0)
		g = binary.LittleEndian.AppendUint16(g, uint16(caps>>16))
		g = append(g, 21)
		g = append(g, make([]byte, 10)...)
		g = append(g, salt[8:]...)
		g = append(g, 0)
		g = append(g, "mysql_native_password\x00"...)
		myPacket(c, 0, g)
		// Read the SSL request packet exactly, with no buffered reader:
		// the client pipelines its ClientHello right behind it, and a
		// bufio.Reader would swallow those bytes into its buffer, leaving
		// the TLS handshake waiting for a hello that already arrived.
		var h [4]byte
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, c, int64(h[0])|int64(h[1])<<8|int64(h[2])<<16); err != nil {
			return
		}
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		if tc.Handshake() != nil {
			return
		}
		tbr := bufio.NewReader(tc)
		myRead(tbr) // the login packet
		myPacket(tc, 2, []byte{0, 0, 0, 2, 0, 0, 0})
		if _, p := myRead(tbr); len(p) == 1 && p[0] == 0x0e {
			myPacket(tc, 1, []byte{0, 0, 0, 2, 0, 0, 0})
		}
	})
	r := run(t, Spec{Type: "TCP", Target: addr, Opts: map[string]string{"proto": "mysql", "ssl": "yes", "insecure": "yes", "user": "mon", "password": "pw"}})
	want(t, r, VoteOK, ReasonOK)
	if r.TLS == nil || r.TLS.Version != "TLS 1.3" || r.TLS.CertKey != "RSA 2048" {
		t.Fatalf("tls: %+v (%s)", r.TLS, r.Detail)
	}
}

func TestNoTLSInfoPlainHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	r := run(t, Spec{Type: "HTTP", Target: srv.URL})
	want(t, r, VoteOK, ReasonOK)
	if r.TLS != nil {
		t.Fatalf("tls on plain http: %+v", r.TLS)
	}
}
