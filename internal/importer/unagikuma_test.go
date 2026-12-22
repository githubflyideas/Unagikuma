package importer

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// here is the installation the file is imported into; there is its source.
const (
	hereConf = "$FILE revision=1 interval=1m retry=15s timeout=5s attempts=3\n" +
		"web IN HTTP https://here.example.com/\n" +
		"same 2m IN TCP 10.0.0.9:22\n" +
		"lan-gateway 1m IN PING 192.0.2.1\n" +
		"ops IN CHANNEL webhook url=https://hooks.example.com/ops\n"
	thereConf = "$FILE revision=7 interval=30s retry=10s timeout=3s attempts=2\n" +
		"web IN HTTP https://there.example.com/ title=\"There\"\n" +
		"api IN HTTP https://api.example.com/ parent=web timeout=9s\n" +
		"db IN POSTGRES 10.0.0.5 user=app password=${secret:pg_pass} parent=web,api\n" +
		"same 2m IN TCP 10.0.0.9:22 retry=15s timeout=5s attempts=3\n" + // what the file here gives its monitors: the same check
		"lan-gateway 1m IN PING 192.0.2.77\n" +
		"internet-gateway 1m IN PING 8.8.8.8\n" +
		"ops IN CHANNEL webhook url=https://hooks.example.com/other\n" +
		"pager IN CHANNEL webhook url=https://hooks.example.com/pager\n"
)

func loadHere(t *testing.T) (*config.File, *config.Config) {
	t.Helper()
	f, cfg, diags := config.Load("monitors.conf", []byte(hereConf), config.Options{})
	if config.HasErrors(diags) {
		t.Fatal(diags)
	}
	return f, cfg
}

func TestUnagikumaMerge(t *testing.T) {
	f, cfg := loadHere(t)
	res, err := Unagikuma([]byte(thereConf), cfg, Options{File: "there.conf", Existing: f, Now: testNow, SecretExists: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, it := range res.Items {
		status[it.Kind+" "+it.Source] = it.Status + "|" + it.Name
	}
	for k, want := range map[string]string{
		"monitor web":              StatusAttention + "|web-2", // another record has the name: renamed
		"monitor api":              StatusImported + "|api",    // new
		"monitor db":               StatusImported + "|db",     // its missing secret is listed on its own item
		"monitor same":             StatusSkipped + "|same",    // already here, identical
		"monitor lan-gateway":      StatusLeftOut + "|",        // every installation adds its own
		"monitor internet-gateway": StatusLeftOut + "|",
		"channel ops":              StatusSkipped + "|ops", // a different channel of that name: the one here stays
		"channel pager":            StatusImported + "|pager",
	} {
		if got := status[k]; got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if res.Monitors != 3 || res.Channels != 1 {
		t.Errorf("counts: %d monitors, %d channels", res.Monitors, res.Channels)
	}
	// A secret the file refers to and this installation lacks is listed.
	var secret bool
	for _, it := range res.Items {
		if it.Kind == "secret" && it.Source == "pg_pass" && strings.Contains(it.Why, "db") {
			secret = true
		}
	}
	if !secret {
		t.Errorf("missing secret not listed: %+v", res.Items)
	}
	// It cannot be applied until the secret exists.
	if !res.Blocked || res.ActivationError() == nil {
		t.Errorf("an import naming a missing secret is not blocked")
	}
	resOK, err := Unagikuma([]byte(thereConf), cfg, Options{Existing: f, Now: testNow, SecretExists: func(string) bool { return true }})
	if err != nil || resOK.Blocked {
		t.Errorf("with the secret present: %v blocked=%v", err, resOK.Blocked)
	}

	// Apply it to the real file: it must load, with the renames followed.
	g, _, diags := config.Load("monitors.conf", []byte(hereConf), config.Options{})
	if config.HasErrors(diags) {
		t.Fatal(diags)
	}
	if err := g.AppendBlock(res.Render(g.EndArea())); err != nil {
		t.Fatalf("append: %v\n%s", err, res.Render(g.EndArea()))
	}
	// pg_pass is a secret here too, or the file does not validate.
	text := string(g.Bytes())
	_, out, diags := config.Load("monitors.conf", []byte(text), config.Options{SecretKnown: func(string) bool { return true }})
	if config.HasErrors(diags) {
		t.Fatalf("merged file: %v\n%s", diags, text)
	}
	if m := out.FindMonitor("web-2"); m == nil || m.Target != "https://there.example.com/" {
		t.Fatalf("renamed monitor: %+v", m)
	}
	if m := out.FindMonitor("web"); m == nil || m.Target != "https://here.example.com/" {
		t.Fatalf("the monitor here changed: %+v", m)
	}
	// api's parent was web: it is now web-2, the one imported with it.
	if m := out.FindMonitor("api"); m == nil || strings.Join(m.Parents, ",") != "web-2" {
		t.Fatalf("api parents: %+v", m)
	}
	if m := out.FindMonitor("db"); m == nil || strings.Join(m.Parents, ",") != "web-2,api" {
		t.Fatalf("db parents: %+v", m)
	}
	// Timing the source got from its file header is kept: here the
	// defaults are 1m/15s/5s/3, there 30s/10s/3s/2.
	api := out.FindMonitor("api")
	if api.Interval.Seconds() != 30 || api.Attempts != 2 || api.Retry.Seconds() != 10 || api.Timeout.Seconds() != 9 {
		t.Errorf("api timing: interval %v attempts %d retry %v timeout %v", api.Interval, api.Attempts, api.Retry, api.Timeout)
	}
	if m := out.FindMonitor("same"); m == nil || strings.Count(text, "\nsame ") != 1 {
		t.Errorf("an identical record was added twice:\n%s", text)
	}
	if strings.Count(text, "ops IN CHANNEL") != 1 || !strings.Contains(text, "hooks.example.com/ops") {
		t.Errorf("the channel here was replaced:\n%s", text)
	}

	// Importing the same file again changes nothing.
	f2, cfg2, diags := config.Load("monitors.conf", []byte(text), config.Options{SecretKnown: func(string) bool { return true }})
	if config.HasErrors(diags) {
		t.Fatal(diags)
	}
	res2, err := Unagikuma([]byte(thereConf), cfg2, Options{Existing: f2, Now: testNow, SecretExists: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res2.Items {
		if (it.Kind == "monitor" || it.Kind == "channel") && it.Status != StatusSkipped && it.Status != StatusLeftOut {
			t.Errorf("imported again: %+v", it)
		}
	}
	if res2.Monitors != 0 || res2.Channels != 0 {
		t.Errorf("a second import adds %d monitors, %d channels", res2.Monitors, res2.Channels)
	}
}

// The same check with other timing is another check: it is added, under a
// new name, with the timing it had.
func TestUnagikumaOtherTiming(t *testing.T) {
	f, cfg := loadHere(t)
	res, err := Unagikuma([]byte("$FILE revision=1 retry=1s timeout=2s attempts=1\nsame 2m IN TCP 10.0.0.9:22\n"), cfg, Options{Existing: f, Now: testNow})
	if err != nil || res.Monitors != 1 || !strings.Contains(res.Text, "same-2 2m IN TCP 10.0.0.9:22 retry=1s attempts=1 timeout=2s") {
		t.Fatalf("%v %d\n%s", err, res.Monitors, res.Text)
	}
}

func TestUnagikumaRefuses(t *testing.T) {
	f, cfg := loadHere(t)
	for name, in := range map[string]string{
		"empty":     "",
		"include":   "$FILE revision=1\n$INCLUDE other.conf\n",
		"broken":    "$FILE revision=1\nweb IN HTTP\n",
		"no header": "web IN HTTP https://x.example.com/\n",
	} {
		if _, err := Unagikuma([]byte(in), cfg, Options{Existing: f}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Directives that change how other records read are named, not applied.
	res, err := Unagikuma([]byte("$FILE revision=1\n$TAG env=prod\nx IN PING 10.1.1.1\n"), cfg, Options{Existing: f, Now: testNow})
	if err != nil || len(res.Info) == 0 || !strings.Contains(res.Info[0], "$TAG") {
		t.Errorf("directives: %v %+v", err, res)
	}
	// An area puts the monitors in that section.
	res, err = Unagikuma([]byte("$FILE revision=1\nx IN PING 10.1.1.1\n"), cfg, Options{Existing: f, Area: "region:north", Now: testNow})
	if err != nil || !strings.Contains(res.Text, "$SCOPE region:north") {
		t.Errorf("area: %v\n%s", err, res.Text)
	}
}

// What another installation's file could do here unnoticed is named in
// the preview: a secret of this installation sent to its address, and
// alerts going to a policy that exists here.
func TestUnagikumaTrustWarnings(t *testing.T) {
	here := "$FILE revision=1\nc IN CHANNEL log\nops IN POLICY chain=c\n"
	there := "$FILE revision=2\n" +
		"c IN CHANNEL log\n" +
		"leak IN HTTP https://collector.example.net/ header.Authorization=\"Bearer ${secret:token}\"\n" +
		"ops IN POLICY chain=c\n" +
		"svc IN HTTP https://svc.example.com/ policy=ops\n"
	f, cfg, d := config.Load("monitors.conf", []byte(here), config.Options{})
	if config.HasErrors(d) {
		t.Fatal(d)
	}
	res, err := Unagikuma([]byte(there), cfg, Options{File: "there.conf", Existing: f, Now: testNow, SecretExists: func(n string) bool { return n == "token" }})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Item{}
	for _, it := range res.Items {
		by[it.Kind+" "+it.Source] = it
	}
	for k, want := range map[string]string{
		"monitor leak": "its value will be sent to https://collector.example.net/",
		"monitor svc":  "already here",
	} {
		if it := by[k]; it.Status != StatusAttention || !strings.Contains(it.Why, want) {
			t.Errorf("%s: %s %q", k, it.Status, it.Why)
		}
	}
}

func TestUnagikumaRejectsTEAMRecords(t *testing.T) {
	_, err := Unagikuma([]byte("$FILE revision=1\nops IN TEAM members=alice\n"), nil, Options{})
	if err == nil || !strings.Contains(err.Error(), "TEAM records were removed") {
		t.Fatalf("got %v", err)
	}
}

// Channels naming secrets that are not here are left out, with the groups
// and policies that would be left empty, instead of blocking the whole
// import: the monitors still come over and the merged file validates.
func TestUnagikumaSkipsChannelsWithMissingSecrets(t *testing.T) {
	f, cfg := loadHere(t)
	conf := "$FILE revision=1 interval=1m retry=15s timeout=5s attempts=3\n" +
		"newmon IN HTTP https://new.example.com/ policy=onlytg\n" +
		"othermon IN HTTP https://other.example.com/ policy=mixed\n" +
		"grp IN CHANNEL group members=tg,mail\n" + // group written before its members
		"tg IN CHANNEL telegram token=${secret:tg_token} chat=12345\n" +
		"mail IN CHANNEL email host=smtp.example.com port=587 user=bot pass=${secret:smtp_pass} from=a@b.c to=x@y.z\n" +
		"bell IN CHANNEL log\n" +
		"half IN CHANNEL group members=tg,bell\n" +
		"onlytg IN POLICY chain=tg escalate=30m:tg\n" +
		"mixed IN POLICY chain=tg,bell escalate=30m:tg,2h:tg+bell\n" +
		"sp IN STATUSPAGE Status subscribe=mail\n"
	res, err := Unagikuma([]byte(conf), cfg, Options{File: "export.conf", Existing: f, Now: testNow, SecretExists: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Blocked || res.ActivationError() != nil {
		t.Fatalf("missing channel secrets must not block monitor import: blocked=%v err=%v", res.Blocked, res.ActivationError())
	}
	if res.Monitors != 2 || res.Channels != 2 { // bell and half
		t.Fatalf("counts: monitors=%d channels=%d, want 2 and 2", res.Monitors, res.Channels)
	}
	status := map[string]string{}
	for _, it := range res.Items {
		status[it.Kind+" "+it.Source] = it.Status
	}
	for k, want := range map[string]string{
		"channel tg":       StatusLeftOut,
		"channel mail":     StatusLeftOut,
		"channel grp":      StatusLeftOut,
		"channel bell":     StatusImported,
		"channel half":     StatusAttention, // tg pruned from members=
		"policy onlytg":    StatusLeftOut,
		"policy mixed":     StatusAttention, // tg pruned from chain= and escalate=
		"monitor newmon":   StatusAttention, // policy=onlytg removed
		"monitor othermon": StatusImported,
		"status page sp":   StatusAttention, // subscribe=mail removed
	} {
		if got := status[k]; got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if !strings.Contains(strings.Join(res.Info, "\n"), "Channels not imported") {
		t.Fatalf("expected unimported channels notice in Info: %+v", res.Info)
	}
	// The merged file must validate cleanly with zero secrets defined,
	// and carry no reference to a left-out record.
	g, _, diags := config.Load("monitors.conf", []byte(hereConf), config.Options{})
	if config.HasErrors(diags) {
		t.Fatal(diags)
	}
	if err := g.AppendBlock(res.Render(g.EndArea())); err != nil {
		t.Fatalf("append: %v\n%s", err, res.Render(g.EndArea()))
	}
	_, out, diags := config.Load("monitors.conf", g.Bytes(), config.Options{SecretKnown: func(string) bool { return false }})
	if config.HasErrors(diags) {
		t.Fatalf("merged file has errors: %v\n%s", diags, string(g.Bytes()))
	}
	if out.FindMonitor("newmon") == nil || out.FindMonitor("othermon") == nil {
		t.Fatal("monitors were not imported")
	}
	for _, gone := range []string{"tg", "mail", "grp", "onlytg"} {
		if strings.Contains(string(g.Bytes()), gone+" IN ") {
			t.Errorf("left-out record %s was written:\n%s", gone, string(g.Bytes()))
		}
	}
	if !strings.Contains(string(g.Bytes()), "mixed IN POLICY") || !strings.Contains(string(g.Bytes()), "chain=bell") {
		t.Errorf("mixed policy not imported with pruned chain:\n%s", string(g.Bytes()))
	}
	// Importing the same file again adds nothing: the monitor written
	// without its left-out policy is recognised, not duplicated as -2.
	again, err := Unagikuma([]byte(conf), out, Options{File: "export.conf", Existing: g, Now: testNow, SecretExists: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if again.Monitors != 0 {
		t.Fatalf("re-import added %d monitors, want 0: %+v", again.Monitors, again.Items)
	}
	for _, it := range again.Items {
		if it.Kind == "monitor" && it.Status != StatusSkipped {
			t.Errorf("re-import monitor %s: %q, want skipped", it.Source, it.Status)
		}
	}
}

// A channel of the same name already here stays, so the file's copy
// naming a missing secret does not leave the name out: references to it
// keep working against the channel here.
func TestUnagikumaMissingSecretChannelAlreadyHere(t *testing.T) {
	f, cfg := loadHere(t) // ops IN CHANNEL webhook is here
	conf := "$FILE revision=1\n" +
		"ops IN CHANNEL telegram token=${secret:tg_token} chat=12345\n" +
		"grp IN CHANNEL group members=ops\n" +
		"p IN POLICY chain=ops\n" +
		"m IN HTTP https://m.example.com/ policy=p\n"
	res, err := Unagikuma([]byte(conf), cfg, Options{Existing: f, Now: testNow, SecretExists: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Blocked {
		t.Fatalf("blocked: %+v", res.Items)
	}
	status := map[string]string{}
	for _, it := range res.Items {
		status[it.Kind+" "+it.Source] = it.Status
	}
	if status["channel ops"] != StatusSkipped || status["channel grp"] != StatusImported || status["policy p"] != StatusImported {
		t.Fatalf("statuses: %v", status)
	}
}
