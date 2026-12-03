package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {

	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestReleaseWorkflowNeedsFullCI(t *testing.T) {
	root := repoRoot(t)
	ci := loadWorkflow(t, filepath.Join(root, ".github", "workflows", "ci.yml"))
	rel := loadWorkflow(t, filepath.Join(root, ".github", "workflows", "release.yml"))

	// ci.yml is reusable and still runs on pull requests and branch pushes.
	on := mapOf(ci["on"])
	if _, ok := on["workflow_call"]; !ok {
		t.Fatal("ci.yml is not callable as a reusable workflow")
	}
	if _, ok := on["pull_request"]; !ok {
		t.Fatal("ci.yml no longer runs on pull requests")
	}
	// GitHub skips branch pushes when push: has tags or tags-ignore
	// and no branches / branches-ignore filter. A merge to main
	// would then not start CI.
	push := mapOf(on["push"])
	if _, hasTags := firstPresent(push, "tags", "tags-ignore"); hasTags {
		if _, ok := firstPresent(push, "branches", "branches-ignore"); !ok {
			t.Fatal("ci.yml push has a tags filter without a branches filter; GitHub would skip branch pushes")
		}
	}
	branches := asStrings(push["branches"])
	if !contains(branches, "**") {
		t.Fatalf("ci.yml push branches %v, want ** so every branch push still runs CI", branches)
	}

	jobs := mapOf(ci["jobs"])
	for _, name := range []string{"test", "lint", "e2e", "os"} {
		if _, ok := jobs[name]; !ok {
			t.Fatalf("ci.yml is missing the %s job; release would not wait for it", name)
		}
	}
	osJob := mapOf(jobs["os"])
	strat := mapOf(osJob["strategy"])
	matrix := mapOf(strat["matrix"])
	oses := asStrings(matrix["os"])
	got := strings.Join(oses, " ")
	if !strings.Contains(got, "macos-latest") || !strings.Contains(got, "windows-latest") {
		t.Fatalf("ci os matrix: %q, want macos and windows", got)
	}

	relJobs := mapOf(rel["jobs"])
	ciJob := mapOf(relJobs["ci"])
	uses, _ := ciJob["uses"].(string)
	if uses != "./.github/workflows/ci.yml" {
		t.Fatalf("release ci job uses %q, want the repo ci.yml", uses)
	}
	release := mapOf(relJobs["release"])
	needs := asStrings(release["needs"])
	if !contains(needs, "ci") {
		t.Fatalf("the release job does not need ci (needs=%v); a failing CI would not block a publish", needs)
	}

	// The short gofmt/vet/unit-only checks must not be a substitute
	// for waiting on CI: the release job has no such step.
	for _, step := range asList(release["steps"]) {
		m := mapOf(step)
		run, _ := m["run"].(string)
		name, _ := m["name"].(string)
		if strings.Contains(run, "go test ./...") && !strings.Contains(run, "release-guard") {
			t.Fatalf("release job still runs its own short tests (%s); CI already covers them", name)
		}
	}
}

// TestFailingCIBlocksRelease is the dry-run of the job graph: when the
// reusable CI job has not succeeded, the release job is not runnable.
// GitHub Actions implements this from `needs: ci`; we do not push a
// tag or publish a release to prove it.
func TestFailingCIBlocksRelease(t *testing.T) {
	root := repoRoot(t)
	rel := loadWorkflow(t, filepath.Join(root, ".github", "workflows", "release.yml"))
	runnable := jobsReady(mapOf(rel["jobs"]), map[string]string{"ci": "failure"})
	if contains(runnable, "release") {
		t.Fatal("release was runnable after CI failed")
	}
	runnable = jobsReady(mapOf(rel["jobs"]), map[string]string{"ci": "success"})
	if !contains(runnable, "release") {
		t.Fatal("release was not runnable after CI succeeded")
	}
}

func TestReleaseGuard(t *testing.T) {
	root := repoRoot(t)
	script := filepath.Join(root, "scripts", "release-guard.sh")
	dir := t.TempDir()
	changelog := filepath.Join(dir, "CHANGELOG.md")
	openapi := filepath.Join(dir, "openapi.json")
	mustWrite(t, changelog, "# Changelog\n## v3.2.11 — 2026-12-03\n\n- fix\n")
	mustWrite(t, openapi, `{"info":{"version":"3.2.11"}}`+"\n")
	sha := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	okEnv := []string{
		"TAG=v3.2.11",
		"RELEASE_SHA=" + sha,
		"MAIN_SHA=" + sha,
		"CHANGELOG=" + changelog,
		"OPENAPI=" + openapi,
		"EXISTING_RELEASES=v3.2.9 v3.2.10",
	}

	if out, err := runGuard(t, script, dir, okEnv...); err != nil {
		t.Fatalf("valid tag: %v\n%s", err, out)
	}

	cases := []struct {
		name string
		env  []string
		want string
	}{
		{"not the tip of main", []string{"MAIN_SHA=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}, "not the tip of main"},
		{"older than a release", []string{"EXISTING_RELEASES=v3.2.11 v3.2.12"}, "not greater than the highest existing release"},
		{"equal to a release", []string{"EXISTING_RELEASES=v3.2.11"}, "not greater than the highest existing release"},
		{"openapi mismatch", []string{}, "openapi version"}, // overwritten below
		{"no changelog section", []string{}, "CHANGELOG.md has no"},
		{"bad tag shape", []string{"TAG=v3.2.11-rc.1"}, "tag must look like"},
	}
	// fill the two that need a different file
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := append([]string{}, okEnv...)
			env = append(env, tc.env...)
			switch tc.name {
			case "openapi mismatch":
				other := filepath.Join(dir, "oa-wrong.json")
				mustWrite(t, other, `{"info":{"version":"3.2.10"}}`+"\n")
				env = append(env, "OPENAPI="+other)
			case "no changelog section":
				other := filepath.Join(dir, "cl-wrong.md")
				mustWrite(t, other, "# Changelog\n## v3.2.10 — 2026-12-03\n")
				env = append(env, "CHANGELOG="+other)
			}
			out, err := runGuard(t, script, dir, env...)
			if err == nil {
				t.Fatalf("wanted a refusal, got success:\n%s", out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Fatalf("output %q, want substring %q", out, tc.want)
			}
		})
	}
}

func runGuard(t *testing.T, script, dir string, env ...string) ([]byte, error) {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		bash, err := exec.LookPath("bash")
		if err != nil {
			t.Fatal("windows tests need Git Bash to run scripts/release-guard.sh")
		}
		cmd = exec.Command(bash, bashPath(script))
		for i, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && (k == "CHANGELOG" || k == "OPENAPI") {
				env[i] = k + "=" + bashPath(v)
			}
		}
	} else {
		cmd = exec.Command(script)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	return cmd.CombinedOutput()
}

// bashPath turns a Windows path into the /d/foo form Git Bash expects.
func bashPath(p string) string {
	p = filepath.ToSlash(p)
	if len(p) >= 2 && p[1] == ':' {
		return "/" + strings.ToLower(string(p[0])) + p[2:]
	}
	return p
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadWorkflow(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseSimpleYAML(b)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

func mapOf(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asList(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func asStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func contains(s []string, w string) bool {
	for _, v := range s {
		if v == w {
			return true
		}
	}
	return false
}

// jobsReady returns jobs whose needs have all succeeded, given the
// status of already-finished jobs. A missing need is treated as not
// succeeded.
func firstPresent(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	return nil, false
}

func jobsReady(jobs map[string]any, done map[string]string) []string {
	var ready []string
	for name, raw := range jobs {
		if _, ok := done[name]; ok {
			continue
		}
		needs := asStrings(mapOf(raw)["needs"])
		ok := true
		for _, n := range needs {
			if done[n] != "success" {
				ok = false
				break
			}
		}
		if ok && len(needs) > 0 {
			ready = append(ready, name)
		}
		if ok && len(needs) == 0 {
			ready = append(ready, name)
		}
	}
	return ready
}
