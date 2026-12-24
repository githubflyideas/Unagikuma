package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/backup"
	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

const newerConfig = `$FILE revision=2026122401 master=a interval=60s
$SET engine.first-round-delay=0s made.up-later=5
bj IN NODE "Beijing"
bird IN CHANNEL carrier-pigeon to=roof
page IN POLICY chain=bird
web IN HTTP https://example.com/ parent=bus
bus IN MQTT mq.example.com made-up=yes title="Bus"
`

func memberOf(t *testing.T, text string) (*App, string) {
	t.Helper()
	a, _, _, dir := newApp(t, testConfig)
	t.Cleanup(func() { a.store.Close() })
	if err := os.WriteFile(filepath.Join(dir, agentFile), mustJSON(Membership{Node: "bj", Server: "https://offline.invalid"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, replicaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, replicaDir, replicaConfig), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	a.loadMembership()
	a.loadReplica()
	return a, dir
}

// A member runs all it can read of a newer master's file, says so for each
// check it cannot run, and tells the master.
func TestMemberRunsWhatItCanReadOfANewerMaster(t *testing.T) {
	a, _ := memberOf(t, newerConfig)
	ec, ok := a.localEngineConfig()
	if !ok || len(ec.Monitors) != 2 {
		t.Fatalf("checks %d monitors, want 2", len(ec.Monitors))
	}
	for _, m := range ec.Monitors {
		switch m.Name {
		case "web":
			if m.LeftOut != "" {
				t.Error("web is readable:", m.LeftOut)
			}
		case "bus":
			if !strings.Contains(m.LeftOut, "made-up") || !strings.Contains(m.LeftOut, "upgrade") || m.LeftOutReason != probe.ReasonNeedsUpgrade || m.Title != "Bus" || m.Paused {
				t.Errorf("%+v", m)
			}
		}
	}
	if ch := ec.Channels["bird"]; !strings.Contains(ch.NoRecipients, "upgrade") {
		t.Errorf("a channel this release cannot read must fail with its reason, so the next one is tried: %+v", ch)
	}
	left, refused := a.configLeft()
	if refused != "" || strings.Join(left, ",") != "bus,$SET made.up-later=,bird" {
		t.Errorf("reported %q %q", left, refused)
	}
	if st := a.ReplicaStatus(); len(st.Unreadable) != 3 || st.Refused != "" || st.Monitors != 2 {
		t.Errorf("%+v", st)
	}
	// The pages show the file as the master wrote it.
	if cs := a.EffectiveConfigState(); cs.Text != newerConfig || cs.Config.FindMonitor("bus") == nil {
		t.Error("the text shown is not the master's")
	}
}

// A copy with no usable part does not replace the one in use, neither in
// memory nor for the next start.
func TestMemberKeepsTheLastUsableConfiguration(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	a, dir := memberOf(t, newerConfig)
	runs(src, "$FILE revision=2026122402 master=a\n$VERSION 2\nweb IN HTTP https://example.com/\n")
	rec := httptest.NewRecorder()
	if err := src.writeState(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, standbyDir), 0o700); err != nil {
		t.Fatal(err)
	}
	ar := filepath.Join(dir, "state")
	if err := os.WriteFile(ar, rec.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.keepReplicaCopy(ar, rec.Header().Get(cluster.StateKeyHeader)); err == nil {
		t.Fatal("a file of a later syntax was used")
	}
	if ec, ok := a.localEngineConfig(); !ok || len(ec.Monitors) != 2 {
		t.Fatal("the checks stopped")
	}
	if _, refused := a.configLeft(); !strings.Contains(refused, "newer unagikuma") {
		t.Errorf("the master is not told why: %q", refused)
	}
	b, err := os.ReadFile(filepath.Join(dir, replicaDir, replicaConfig))
	if err != nil || string(b) != newerConfig {
		t.Fatalf("a restart would find an unusable copy: %v", err)
	}
}

// Taking over with a file this release cannot fully read must not leave a
// master that checks nothing; what it left out stays in the file.
func TestPromoteWithAConfigurationOfANewerRelease(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	runs(src, newerConfig)
	dst, _, _, dir := newApp(t, testConfig)
	dst.store.Close()
	if err := os.WriteFile(filepath.Join(dir, agentFile), mustJSON(Membership{Node: "bj", Server: "https://offline.invalid"}), 0o600); err != nil {
		t.Fatal(err)
	}
	promoteFrom(t, src, dir)
	b, err := os.ReadFile(filepath.Join(dir, "monitors.conf"))
	if err != nil {
		t.Fatal(err)
	}
	_, cfg, d := config.Load("m", b, checkOptions(Options{}))
	if config.HasErrors(d) || cfg.MName != "bj" || cfg.FindMonitor("web") == nil || !cfg.FindMonitor("bus").Disabled {
		t.Fatalf("%v\n%s", d, b)
	}
	if !strings.Contains(string(b), `; bus IN MQTT mq.example.com made-up=yes title="Bus"`) {
		t.Errorf("the check as written is lost:\n%s", b)
	}
}

// A takeover does not fail over a variable the server is allowed to read.
func TestPromoteWithAllowedVariable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	text := "$FILE revision=2026122401 master=a\nb IN NODE b\nweb IN HTTP https://example.com/ bearer=${env:SITE_TOKEN}\n"
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adoptPromotedConfig(p, "b", checkOptions(Options{AllowEnv: []string{"SITE_TOKEN"}})); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "set aside") {
		t.Fatalf("%s", b)
	}
	// Where it is not allowed, the server takes over without that check.
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adoptPromotedConfig(p, "b", checkOptions(Options{})); err != nil {
		t.Fatal(err)
	}
}

// runs makes a server one of a newer release that runs text.
func runs(a *App, text string) {
	a.cfg.mu.Lock()
	a.cfg.cur.Text = text
	a.cfg.mu.Unlock()
}

// The members get what the master runs, not a file on its disk that it
// refused: a half-written hand edit would otherwise run on them alone.
func TestStateHoldsTheConfigurationThatRuns(t *testing.T) {
	src, _, _, dir := newApp(t, testConfig)
	defer src.store.Close()
	runs(src, newerConfig)
	if err := os.WriteFile(filepath.Join(dir, "monitors.conf"), []byte("$FILE revision=2026122409\nhalf an edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := src.writeState(rec); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if _, err := backup.Restore(rec.Body, out, filepath.Join(out, "c"), rec.Header().Get(cluster.StateKeyHeader), true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "c")); string(b) != newerConfig {
		t.Error("the file was changed")
	}
}

// A change made while a copy is under way is not lost: one more copy
// follows, and a hundred changes are still one more.
func TestNoticeDuringACopyIsFollowedByOneMore(t *testing.T) {
	var l latest
	var version, copied, copies atomic.Int64
	started, release := make(chan struct{}, 10), make(chan struct{})
	f := func() bool {
		v := version.Load()
		copies.Add(1)
		started <- struct{}{}
		<-release
		copied.Store(v)
		return true
	}
	done := make(chan struct{})
	version.Store(1)
	go func() { l.run(f); close(done) }()
	<-started
	version.Store(2)
	for range 100 {
		l.run(f) // returns at once
	}
	close(release)
	<-done
	if copied.Load() != 2 || copies.Load() != 2 {
		t.Fatalf("runs version %d after %d copies; want version 2 after 2", copied.Load(), copies.Load())
	}
}
