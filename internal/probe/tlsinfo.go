package probe

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
)

// tlsInfo reads what a finished handshake negotiated. Only the agreed
// facts are reported: a negotiated post-quantum hybrid group proves the
// peer accepts it, but nothing here claims what else the peer would
// accept — that would take extra handshakes, which a check does not make.
func tlsInfo(cs *tls.ConnectionState) *TLSInfo {
	if cs == nil || cs.Version == 0 {
		return nil
	}
	info := &TLSInfo{
		Version:     tls.VersionName(cs.Version),
		CipherSuite: tls.CipherSuiteName(cs.CipherSuite),
		KeyExchange: groupName(cs.CurveID),
		PostQuantum: isPostQuantum(cs.CurveID),
	}
	if cs.Version < tls.VersionTLS12 {
		info.Weak = append(info.Weak, "old_tls")
	}
	if len(cs.PeerCertificates) > 0 {
		leaf := cs.PeerCertificates[0]
		info.CertSignature = leaf.SignatureAlgorithm.String()
		info.CertKey = certKeyName(leaf)
		switch leaf.SignatureAlgorithm {
		case x509.MD2WithRSA, x509.MD5WithRSA, x509.SHA1WithRSA, x509.ECDSAWithSHA1, x509.DSAWithSHA1:
			info.Weak = append(info.Weak, "weak_signature")
		}
		if key, ok := leaf.PublicKey.(*rsa.PublicKey); ok && key.N.BitLen() < 2048 {
			info.Weak = append(info.Weak, "small_key")
		}
	}
	return info
}

// groupName writes a key exchange group the way people write it.
func groupName(id tls.CurveID) string {
	switch id {
	case 0:
		return "" // no group negotiated (RSA key transport, a resumed session)
	case tls.CurveP256:
		return "P-256"
	case tls.CurveP384:
		return "P-384"
	case tls.CurveP521:
		return "P-521"
	default:
		return id.String() // X25519, X25519MLKEM768, ...
	}
}

func isPostQuantum(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return true
	}
	return false
}

// certKeyName names the certificate's public key: its kind and size.
func certKeyName(leaf *x509.Certificate) string {
	switch key := leaf.PublicKey.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", key.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA " + key.Curve.Params().Name
	case ed25519.PublicKey:
		return "Ed25519"
	default:
		return leaf.PublicKeyAlgorithm.String()
	}
}

// annotateTLS records the handshake on the result: the structured
// fields, two plain numbers for the API, and decoded evidence lines, so
// the monitor page and the packet viewer show the same facts.
func annotateTLS(r Result, cs *tls.ConnectionState) Result {
	info := tlsInfo(cs)
	if info == nil {
		return r
	}
	r.TLS = info
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["tls.version"] = tlsVersionNumber(cs.Version)
	if info.PostQuantum {
		r.Metrics["tls.post_quantum"] = 1
	} else {
		r.Metrics["tls.post_quantum"] = 0
	}
	if r.Evidence == nil {
		r.Evidence = &Evidence{}
	}
	fields := []Field{
		{"tls version", info.Version},
		{"cipher suite", info.CipherSuite},
	}
	if info.KeyExchange != "" {
		fields = append(fields, Field{"key exchange", info.KeyExchange})
	}
	if info.PostQuantum {
		fields = append(fields, Field{"post-quantum key exchange", "yes"})
	}
	if info.CertSignature != "" {
		fields = append(fields, Field{"certificate signature", info.CertSignature})
	}
	if info.CertKey != "" {
		fields = append(fields, Field{"certificate key", info.CertKey})
	}
	for _, w := range info.Weak {
		fields = append(fields, Field{"weak", weakText(w, info)})
	}
	r.Evidence.Decoded = append(r.Evidence.Decoded, fields...)
	return r
}

// weakText says a weak state in plain words, for the evidence lines.
// The monitor page says the same from the Weak codes, in its language.
func weakText(code string, info *TLSInfo) string {
	switch code {
	case "old_tls":
		return info.Version + " is old; TLS 1.2 or newer is expected"
	case "weak_signature":
		return "the certificate is signed with " + info.CertSignature
	case "small_key":
		return "the certificate key is small (" + info.CertKey + ")"
	}
	return code
}

func tlsVersionNumber(v uint16) float64 {
	switch v {
	case tls.VersionTLS10:
		return 1.0
	case tls.VersionTLS11:
		return 1.1
	case tls.VersionTLS12:
		return 1.2
	case tls.VersionTLS13:
		return 1.3
	}
	return 0
}
