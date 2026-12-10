package config

import (
	"strings"
	"testing"
)

// deleteAndReload deletes a channel and loads the result as a save would.
func deleteAndReload(t *testing.T, src, name string) (string, *Config, error) {
	t.Helper()
	f, _, ds := load(t, src)
	if errs := errorsOf(ds); len(errs) > 0 {
		t.Fatalf("source errors: %v", errs)
	}
	if err := f.DeleteChannel(name); err != nil {
		return string(f.Bytes()), nil, err
	}
	out := string(f.Bytes())
	_, cfg, ds := load(t, out)
	if errs := errorsOf(ds); len(errs) > 0 {
		t.Fatalf("after deleting %s the file is refused: %v\n%s", name, errs, out)
	}
	return out, cfg, nil
}

// TestDeleteChannelLastInUsedChainRefused: the chain's last channel of a
// policy with escalation and monitors cannot go; nothing is changed.
func TestDeleteChannelLastInUsedChainRefused(t *testing.T) {
	for _, src := range []string{
		soa + "a IN CHANNEL log\nb IN CHANNEL log\npager IN POLICY chain=a escalate=30m:b\nweb IN TCP 10.0.0.1:80 policy=pager\n",
		soa + "a IN CHANNEL log\nb IN CHANNEL log\npager IN POLICY chain=a escalate=30m:b\n",
		soa + "a IN CHANNEL log\npager IN POLICY chain=a\nweb IN TCP 10.0.0.1:80 policy=pager\n",
	} {
		out, _, err := deleteAndReload(t, src, "a")
		if err == nil || !strings.Contains(err.Error(), "pager") {
			t.Fatalf("want refusal naming pager, got %v\n%s", err, out)
		}
		if out != src {
			t.Fatalf("file changed on refusal:\n%s", out)
		}
	}
}

// TestDeleteChannelBarePolicyGoes: the first channel, with the bare
// default policy made for it, can still be deleted.
func TestDeleteChannelBarePolicyGoes(t *testing.T) {
	src := soa + "a IN CHANNEL log\ndefault IN POLICY chain=a\n"
	out, _, err := deleteAndReload(t, src, "a")
	if err != nil || strings.Contains(out, "POLICY") {
		t.Fatalf("default policy: %v\n%s", err, out)
	}
}

func TestDeleteChannelSpacedChain(t *testing.T) {
	src := soa + "a IN CHANNEL log\nb IN CHANNEL log\np IN POLICY chain=\"a, b\"\n"
	_, cfg, err := deleteAndReload(t, src, "a")
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.FindPolicy("p"); p == nil || strings.Join(p.Chain, ",") != "b" {
		t.Fatalf("chain: %+v", p)
	}
}

// TestDeleteChannelLastGroupMemberRefused: a group must keep a member,
// so its last one cannot be deleted, and nothing is changed.
func TestDeleteChannelLastGroupMemberRefused(t *testing.T) {
	src := soa + "a IN CHANNEL log\ng IN CHANNEL group members=a\np IN POLICY chain=a,g\n"
	out, _, err := deleteAndReload(t, src, "a")
	if err == nil || !strings.Contains(err.Error(), "g") {
		t.Fatalf("want refusal naming g, got %v\n%s", err, out)
	}
	if out != src {
		t.Fatalf("file changed on refusal:\n%s", out)
	}
}
