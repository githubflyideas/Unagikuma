package app

import (
	"encoding/json"
	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/engine"
	"github.com/githubflyideas/unagikuma/internal/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPromotePreservesLocalRuntime(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	dst, _, _, dir := newApp(t, testConfig)
	inc := &engine.Incident{Monitor: "web", Title: "only-local", State: engine.IncidentState{OpenedAt: time.Now()}}
	if err := dst.store.SaveIncident(inc); err != nil {
		t.Fatal(err)
	}
	if err := dst.store.Audit(store.AuditEntry{Actor: "local", Action: "test", Target: "incident"}); err != nil {
		t.Fatal(err)
	}
	if err := dst.store.SetSetting("runtime-sentinel", "preserved"); err != nil {
		t.Fatal(err)
	}
	if err := dst.secrets.Put("local-only", "secret", nil); err != nil {
		t.Fatal(err)
	}
	before, err := dst.store.VerifyAudit()
	if err != nil || !before.OK {
		t.Fatal(before, err)
	}
	dst.store.Close()
	rec := httptest.NewRecorder()
	if err := src.writeState(rec); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, standbyDir), 0700)
	os.WriteFile(filepath.Join(dir, standbyDir, stateFile), rec.Body.Bytes(), 0600)
	meta := StandbyState{Key: rec.Header().Get(cluster.StateKeyHeader), Term: 1}
	b, _ := json.Marshal(meta)
	os.WriteFile(filepath.Join(dir, standbyDir, stateMetaFile), b, 0600)
	b, _ = json.Marshal(promoteRequest{Term: 2})
	os.WriteFile(filepath.Join(dir, promoteFile), b, 0600)
	ok, err := applyPromote(dir, filepath.Join(dir, "monitors.conf"), checkOptions(Options{}))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	st, err := store.Open(dir, store.Options{Tool: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, err := st.Incident(inc.ID)
	if err != nil || got == nil || got.Title != "only-local" {
		t.Fatalf("incident=%+v %v", got, err)
	}
	if v, _ := st.Setting("runtime-sentinel"); v != "preserved" {
		t.Fatal("settings lost")
	}
	if after, err := st.VerifyAudit(); err != nil || !after.OK || after.Head != before.Head || after.Entries != before.Entries {
		t.Fatal("audit changed", before, after, err)
	}
	key, err := store.LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := st.Secrets(key).Get("local-only"); v != "secret" {
		t.Fatal("local encryption key overwritten")
	}
}

// The licence is the cluster's: a standby that takes over gets the
// master's license.json and the installation number it was issued for, so
// a cluster licensed on its master alone keeps its nodes and monitors
// after a promotion instead of falling back to the free limits.
func TestPromoteTakesTheMastersLicence(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	os.WriteFile(filepath.Join(src.opts.DataDir, "license.json"), []byte(`{"customer":"Test"}`), 0o644)
	os.WriteFile(filepath.Join(src.opts.DataDir, "installation"), []byte("12345678\n"), 0o644)
	dst, _, _, dir := newApp(t, testConfig)
	dst.store.Close()
	os.WriteFile(filepath.Join(dir, "installation"), []byte("87654321\n"), 0o644)
	promoteFrom(t, src, dir)
	for name, want := range map[string]string{"license.json": `{"customer":"Test"}`, "installation": "12345678\n"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
			t.Errorf("%s after the promotion = %q, %v; want the master's %q", name, b, err, want)
		}
	}
}

// A master without a licence leaves the standby's own licence in place.
func TestPromoteKeepsOwnLicenceWhenMasterHasNone(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	os.Remove(filepath.Join(src.opts.DataDir, "license.json"))
	dst, _, _, dir := newApp(t, testConfig)
	dst.store.Close()
	os.WriteFile(filepath.Join(dir, "license.json"), []byte(`{"customer":"Own"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "installation"), []byte("87654321\n"), 0o644)
	promoteFrom(t, src, dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "license.json")); string(b) != `{"customer":"Own"}` {
		t.Errorf("license.json = %q, want the standby's own", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "installation")); string(b) != "87654321\n" {
		t.Errorf("installation = %q, want the standby's own", b)
	}
}

func promoteFrom(t *testing.T, src *App, dir string) {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := src.writeState(rec); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, standbyDir), 0700)
	os.WriteFile(filepath.Join(dir, standbyDir, stateFile), rec.Body.Bytes(), 0600)
	b, _ := json.Marshal(StandbyState{Key: rec.Header().Get(cluster.StateKeyHeader), Term: 1})
	os.WriteFile(filepath.Join(dir, standbyDir, stateMetaFile), b, 0600)
	b, _ = json.Marshal(promoteRequest{Term: 2})
	os.WriteFile(filepath.Join(dir, promoteFile), b, 0600)
	if ok, err := applyPromote(dir, filepath.Join(dir, "monitors.conf"), checkOptions(Options{})); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
