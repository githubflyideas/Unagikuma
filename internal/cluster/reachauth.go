package cluster

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ReachHeader carries the proof that a request to ReachPath comes from a
// member of the cluster: a signature made with the cluster's reach key,
// which the master gives to every node it has a session with. A stranger
// learns nothing from the path: no node name, role, term or view.
const ReachHeader = "X-Unagikuma-Peer"

// reachWindow is how far a signature's time may be from the verifier's:
// the clocks of nodes differ a little.
const reachWindow = 2 * time.Minute

// reachMaxHeader bounds what is read of the header.
const reachMaxHeader = 256

func reachMAC(key []byte, node string, unix int64) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("unagikuma-reach/v1\x00" + node + "\x00" + strconv.FormatInt(unix, 10)))
	return m.Sum(nil)
}

// SignReach makes the header value a node named node sends at now.
func SignReach(key []byte, node string, now time.Time) string {
	u := now.Unix()
	return "v1;" + node + ";" + strconv.FormatInt(u, 10) + ";" + hex.EncodeToString(reachMAC(key, node, u))
}

// VerifyReach checks a header value and returns the node that signed it.
func VerifyReach(key []byte, header string, now time.Time) (string, bool) {
	if len(key) == 0 || len(header) == 0 || len(header) > reachMaxHeader {
		return "", false
	}
	parts := strings.Split(header, ";")
	if len(parts) != 4 || parts[0] != "v1" || parts[1] == "" {
		return "", false
	}
	u, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return "", false
	}
	if d := now.Sub(time.Unix(u, 0)); d > reachWindow || d < -reachWindow {
		return "", false
	}
	mac, err := hex.DecodeString(parts[3])
	if err != nil || !hmac.Equal(mac, reachMAC(key, parts[1], u)) {
		return "", false
	}
	return parts[1], true
}

// ServeReach answers a peer's check with this node's name, view and role,
// to a member of the cluster only: key is the reach key this node holds
// (nil before it has been given one).
func ServeReach(w http.ResponseWriter, r *http.Request, key []byte, now func() time.Time, view func() ReachView) {
	if _, ok := VerifyReach(key, r.Header.Get(ReachHeader), now()); !ok {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "not a member of this cluster", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(view())
}
