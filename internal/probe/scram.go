package probe

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"encoding/base64"
	"errors"
	"hash"
	"strconv"
	"strings"
)

// scramClient is the client side of SCRAM (RFC 5802, 7677), as PostgreSQL,
// MongoDB and Kafka use it. Neither side learns the other's secret: a
// server that does not know the password's verifier fails verify.
type scramClient struct {
	hash                      func() hash.Hash
	user, pass, nonce         string
	firstBare, combined, auth string
	serverKey                 []byte
}

// maxSCRAMIterations bounds the work a server can ask for (well under a
// second); servers use 4,096 to 100,000.
const maxSCRAMIterations = 1 << 20

func newSCRAM(h func() hash.Hash, user, pass string) *scramClient {
	return &scramClient{hash: h, user: user, pass: pass, nonce: base64.RawStdEncoding.EncodeToString(randBytes(18))}
}

func (s *scramClient) clientFirst() string {
	s.firstBare = "n=" + strings.NewReplacer("=", "=3D", ",", "=2C").Replace(s.user) + ",r=" + s.nonce
	return "n,," + s.firstBare
}

func (s *scramClient) mac(key []byte, msg string) []byte {
	h := hmac.New(s.hash, key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}

func (s *scramClient) clientFinal(serverFirst string) (string, error) {
	var salt string
	iter := 0
	for _, kv := range strings.Split(serverFirst, ",") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "r":
			s.combined = v
		case "s":
			salt = v
		case "i":
			iter, _ = strconv.Atoi(v)
		}
	}
	if !strings.HasPrefix(s.combined, s.nonce) || len(s.combined) == len(s.nonce) || salt == "" || iter < 1 || iter > maxSCRAMIterations {
		return "", errors.New("bad server-first message")
	}
	saltB, err := base64.StdEncoding.DecodeString(salt)
	if err != nil {
		return "", errors.New("bad salt in the server-first message")
	}
	salted, err := pbkdf2.Key(s.hash, s.pass, saltB, iter, s.hash().Size())
	if err != nil {
		return "", err
	}
	clientKey := s.mac(salted, "Client Key")
	h := s.hash()
	h.Write(clientKey)
	stored := h.Sum(nil)
	withoutProof := "c=biws,r=" + s.combined
	s.auth = s.firstBare + "," + serverFirst + "," + withoutProof
	sig := s.mac(stored, s.auth)
	proof := make([]byte, len(clientKey))
	for i := range clientKey {
		proof[i] = clientKey[i] ^ sig[i]
	}
	s.serverKey = s.mac(salted, "Server Key")
	return withoutProof + ",p=" + base64.StdEncoding.EncodeToString(proof), nil
}

func (s *scramClient) verify(serverFinal string) bool {
	v, ok := strings.CutPrefix(serverFinal, "v=")
	if !ok || s.serverKey == nil {
		return false
	}
	v, _, _ = strings.Cut(v, ",")
	want := base64.StdEncoding.EncodeToString(s.mac(s.serverKey, s.auth))
	return hmac.Equal([]byte(v), []byte(want))
}
