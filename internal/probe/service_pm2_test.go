package probe

import (
	"bytes"
	"strings"
	"testing"
)

func pm2(t *testing.T, name string) Result {
	t.Helper()
	return run(t, Spec{Type: "SERVICE", Target: name, Opts: map[string]string{"manager": "pm2"}})
}

func TestServicePM2(t *testing.T) {
	list := `[{"name":"api","pm2_env":{"status":"online"}},{"name":"api","pm2_env":{"status":"online"}},{"name":"web","pm2_env":{"status":"errored"}},{"name":"job","pm2_env":{"status":"stopped"}}]`
	fakeServiceTool(t, "linux", list, 0, nil)
	r := pm2(t, "api")
	want(t, r, VoteOK, ReasonOK)
	if !strings.Contains(r.Detail, "2") {
		t.Errorf("instance count missing: %q", r.Detail)
	}
	want(t, pm2(t, "web"), VoteFail, ReasonAssertFailed)
	want(t, pm2(t, "job"), VoteFail, ReasonAssertFailed)
	want(t, pm2(t, "ghost"), VoteFail, ReasonAssertFailed)
	// A cluster with one instance down is down.
	fakeServiceTool(t, "linux", `[{"name":"a","pm2_env":{"status":"online"}},{"name":"a","pm2_env":{"status":"errored"}}]`, 0, nil)
	want(t, pm2(t, "a"), VoteFail, ReasonAssertFailed)
	// Warnings before the JSON are skipped.
	fakeServiceTool(t, "linux", "[PM2] Spawning PM2 daemon\n"+list+"\n", 0, nil)
	want(t, pm2(t, "api"), VoteOK, ReasonOK)
}

func TestServicePM2Misbehaving(t *testing.T) {
	for name, out := range map[string]string{
		"not json":    "pm2: command not found in the lists",
		"truncated":   `[{"name":"api","pm2_env":{"sta`,
		"wrong shape": `{"name":"api"}`,
		"deep":        strings.Repeat("[", 5000),
	} {
		fakeServiceTool(t, "linux", out, 0, nil)
		if r := pm2(t, "api"); r.Vote != VoteFail && r.Vote != VoteAbstain {
			t.Errorf("%s: %+v", name, r)
		}
	}
	fakeServiceTool(t, "linux", "", 1, nil)
	if r := pm2(t, "api"); r.Vote == VoteOK {
		t.Errorf("non-zero exit passed: %+v", r)
	}
}

func TestServiceManagerOption(t *testing.T) {
	for _, o := range []map[string]string{{"manager": "rc"}, {"manager": ""}} {
		if err := Validate(Spec{Type: "SERVICE", Target: "x", Opts: o}); err == nil {
			t.Errorf("accepted %v", o)
		}
	}
	for _, m := range []string{"pm2", "system"} {
		if err := Validate(Spec{Type: "SERVICE", Target: "x", Opts: map[string]string{"manager": m}}); err != nil {
			t.Errorf("manager=%s: %v", m, err)
		}
	}
}

func TestCapWriter(t *testing.T) {
	var b bytes.Buffer
	w := &capWriter{w: &b, n: 10}
	n, err := w.Write(bytes.Repeat([]byte("x"), 100))
	if n != 100 || err != nil || b.Len() != 10 || !w.over {
		t.Errorf("n=%d err=%v len=%d over=%v", n, err, b.Len(), w.over)
	}
}
