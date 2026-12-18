package app

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
)

// A join whose last step fails (the token cannot be stored) leaves nothing
// behind: no half-joined node in monitors.conf, no spent code, so the
// machine can try again with the same code once the fault is gone.
func TestFailedJoinLeavesNothingBehind(t *testing.T) {
	a := newNodeApp(t, nodeConfig(0))
	code, _, err := a.Store().CreateJoinCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Break the token table from outside the store.
	db, err := sql.Open("sqlite", filepath.Join(a.opts.DataDir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE agent_tokens RENAME TO agent_tokens_gone`); err != nil {
		t.Skip("cannot break the token table here:", err)
	}
	req := cluster.JoinRequest{Code: code, Node: "n9", Import: []cluster.ImportRecord{{Name: "web", Type: "HTTP", Target: "http://example.com"}}}
	if _, err := a.AcceptJoin(req); err == nil {
		t.Fatal("the join succeeded without a token")
	}
	if a.Config().Config.FindNode("n9") != nil {
		t.Error("the failed join left its NODE record in monitors.conf")
	}
	if a.Config().Config.HasName("n9-web") {
		t.Errorf("the failed join left its imported monitors in monitors.conf:\n%s", a.Config().Text)
	}
	// The fault goes away: the same code works.
	if _, err := db.Exec(`ALTER TABLE agent_tokens_gone RENAME TO agent_tokens`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := a.AcceptJoin(req); err != nil {
		t.Errorf("the same code no longer works after a failed join: %v", err)
	}
	if n := strings.Count(a.Config().Text, "$SCOPE n9"); n != 1 {
		t.Errorf("%d section markers for n9 after the retry:\n%s", n, a.Config().Text)
	}
}

// When the rollback itself cannot be written, the join's error says so:
// the half-joined node left in monitors.conf is named, not hidden.
func TestFailedJoinRollbackErrorIsReported(t *testing.T) {
	a := newNodeApp(t, nodeConfig(0))
	code, _, err := a.Store().CreateJoinCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(a.opts.DataDir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`ALTER TABLE agent_tokens RENAME TO agent_tokens_gone`); err != nil {
		t.Skip("cannot break the token table here:", err)
	}
	old := joinRollback
	joinRollback = func(*App, string, string, []string) error { return errors.New("disk full") }
	defer func() { joinRollback = old }()
	_, err = a.AcceptJoin(cluster.JoinRequest{Code: code, Node: "n9"})
	if err == nil || !strings.Contains(err.Error(), "disk full") || !strings.Contains(err.Error(), "n9") {
		t.Fatalf("AcceptJoin = %v, want the token error and the failed rollback of n9", err)
	}
}
