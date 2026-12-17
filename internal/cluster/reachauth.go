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

// ReachTimeHeader is set on the refusal of a signature that is genuine but
// too far from the verifier's clock: it carries the verifier's time, so a
// member whose clock is off can sign for it. A signature that is not
// genuine gets no such help.
const ReachTimeHeader = "X-Unagikuma-Peer-Time"

// ReachRefusalTime reads the verifier's time from a refusal that has it.
func ReachRefusalTime(resp *http.Response) (time.Time, bool) {
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		return time.Time{}, false
	}
	v := resp.Header.Get(ReachTimeHeader)
	if len(v) == 0 || len(v) > 20 {
		return time.Time{}, false
	}
	u, err := strconv.ParseInt(v, 10, 64)
	if err != nil || u <= 0 {
		return time.Time{}, false
	}
	return time.Unix(u, 0), true
}

// genuineButSkewed reports a header whose signature is right and whose
// time is outside the window.
func genuineButSkewed(key []byte, header string, now time.Time) bool {
	if len(key) == 0 || len(header) == 0 || len(header) > reachMaxHeader {
		return false
	}
	parts := strings.Split(header, ";")
	if len(parts) != 4 || parts[0] != "v1" || parts[1] == "" {
		return false
	}
	u, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return false
	}
	mac, err := hex.DecodeString(parts[3])
	return err == nil && hmac.Equal(mac, reachMAC(key, parts[1], u))
}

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
		if genuineButSkewed(key, r.Header.Get(ReachHeader), now()) {
			w.Header().Set(ReachTimeHeader, strconv.FormatInt(now().Unix(), 10))
		}
		http.Error(w, "not a member of this cluster", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(view())
}
