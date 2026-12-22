package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/license"
)

// joinedReplica starts a licensed 3-node master and a replica "b" that has
// inherited its licence.
func joinedReplica(t *testing.T) (master, rep *env) {
	t.Helper()
	master = tlsEnv(t, testBind+"b IN NODE \"Node B\"\nc IN NODE \"Node C\"\n")
	master.installLicense(license.File{MaxNodes: 5})
	serverURL := strings.Replace(master.ts.URL, "http://", "https://", 1)
	code, _, err := master.app.CreateRejoinJoinCode(serverURL, "b")
	if err != nil {
		t.Fatalf("rejoin code: %v", err)
	}
	rep = newEnv(t, testBind, nil)
	rep.setup()
	if _, err := rep.app.JoinCluster(context.Background(), app.JoinOptions{Code: code, Node: "b"}); err != nil {
		t.Fatalf("join: %v", err)
	}
	waitUntil(t, func() bool { return rep.app.License().State().Registered })
	return master, rep
}

// A licence change on the master that keeps it registered but changes its
// limits reaches the replica.
func TestReplicaFollowsMasterLicenseLimitChange(t *testing.T) {
	master, rep := joinedReplica(t)
	if got := rep.app.License().State().MaxNodes; got != 5 {
		t.Fatalf("inherited max_nodes = %d, want 5", got)
	}
	master.installLicense(license.File{MaxNodes: 9})
	waitUntil(t, func() bool { return rep.app.License().State().MaxNodes == 9 })
	if !rep.app.License().State().Registered {
		t.Fatal("replica lost registration on a limit-only change")
	}
}

// DELETE /api/v1/license on a replica removes only its own licence file;
// the effective licence, inherited from the master, stays.
func TestReplicaLicenseDeleteReturnsEffectiveView(t *testing.T) {
	_, rep := joinedReplica(t)
	var del struct {
		Registered bool   `json:"registered"`
		Customer   string `json:"customer"`
	}
	if c := rep.do("DELETE", "/api/v1/license", nil, &del); c != 204 && c != 200 {
		t.Fatalf("replica DELETE /api/v1/license: %d", c)
	}
	var get struct {
		Registered bool `json:"registered"`
	}
	if c := rep.do("GET", "/api/v1/license", nil, &get); c != 200 {
		t.Fatalf("replica GET /api/v1/license: %d", c)
	}
	// DELETE answers 204 with no body; what counts is that removing the
	// replica's own (absent) licence file leaves the inherited one.
	if !get.Registered {
		t.Fatalf("after DELETE the replica lost the inherited licence (GET registered=%v, delete body %+v)", get.Registered, del)
	}
}

// When the master's licence file disappears behind the API and the hourly
// re-check notices, the master tells its members, which drop the
// inherited entitlement.
func TestMasterLicenseRecheckTellsReplicas(t *testing.T) {
	master, rep := joinedReplica(t)
	if err := os.Remove(filepath.Join(master.app.DataDir(), license.FileName)); err != nil {
		t.Fatal(err)
	}
	master.app.RecheckLicense()
	waitUntil(t, func() bool { return !rep.app.License().State().Registered })
}
