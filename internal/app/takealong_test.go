package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// copyState gives a member the state of a master, as a sync does.
func copyState(t *testing.T, src, member *App, dir string) {
	t.Helper()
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
	if err := member.keepReplicaCopy(ar, rec.Header().Get(cluster.StateKeyHeader)); err != nil {
		t.Fatal(err)
	}
}

// The channels of a cluster are shared, so its messages are in one language:
// the master's, unless somebody chose another on the machine itself.
func TestMembersWriteInTheLanguageOfTheMaster(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig)
	defer src.store.Close()
	m, dir := memberOf(t, testConfig)
	if err := src.store.SetSetting("message_lang", "zh"); err != nil {
		t.Fatal(err)
	}
	if err := m.store.SetSetting("message_lang", "de"); err != nil { // from before it joined
		t.Fatal(err)
	}
	copyState(t, src, m, dir)
	if got := m.MessageLang(); got != "zh" {
		t.Fatalf("the member writes in %q", got)
	}
	if err := m.SetSetting("message_lang", "ja"); err != nil {
		t.Fatal(err)
	}
	copyState(t, src, m, dir)
	if got := m.MessageLang(); got != "ja" {
		t.Fatalf("the language chosen on the member was replaced by %q", got)
	}
}

// A takeover brings along what people outside rely on: the addresses jobs
// push to, and who asked to be told by e-mail.
func TestTakeoverKeepsPushAddressesAndSubscribers(t *testing.T) {
	src, _, _, _ := newApp(t, testConfig+"nightly IN PUSH period=1d\n")
	defer src.store.Close()
	tok, err := src.PushAddress("nightly")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := src.store.Subscribe("public", "reader@example.com", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.store.ConfirmSubscriber("public", sub.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := src.store.SaveAnnouncement(store.Announcement{Title: "Planned work", Severity: "info"}, false); err != nil {
		t.Fatal(err)
	}
	dst, _, _, dir := newApp(t, testConfig)
	dst.store.Close()
	for range 2 { // a second takeover brings nothing twice
		promoteFrom(t, src, dir)
	}
	st, err := store.Open(dir, store.Options{Tool: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if m, err := st.MonitorByPushToken(tok); err != nil || m != "nightly" {
		t.Errorf("the push address is gone: %q %v", m, err)
	}
	if shown, _ := st.PushToken("nightly"); shown != tok {
		t.Error("the new master shows another push address")
	}
	if l, err := st.Subscribers("public"); err != nil || len(l) != 1 || l[0].Email != "reader@example.com" {
		t.Errorf("subscribers: %+v %v", l, err)
	}
	if n, _ := st.AnnouncementCount(); n != 1 {
		t.Errorf("%d announcements", n)
	}
}
