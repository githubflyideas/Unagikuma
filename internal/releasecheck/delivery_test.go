package releasecheck

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readRepo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + rel)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

// The systemd units are what most installations run under: they must
// reload the configuration (the server re-reads it on SIGHUP), wait before
// restarting a crash loop, and have room for many sockets.
func TestSystemdUnitsAreReadyForProduction(t *testing.T) {
	for _, f := range []string{"contrib/systemd/unagikuma.service", "contrib/systemd/unagikuma@.service"} {
		u := readRepo(t, f)
		for _, want := range []string{"ExecReload=/bin/kill -HUP $MAINPID", "RestartSec=5", "LimitNOFILE=65536", "Restart=on-failure", "DynamicUser=yes", "NoNewPrivileges=yes", "ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes", "TimeoutStopSec="} {
			if !strings.Contains(u, want) {
				t.Errorf("%s lacks %s", f, want)
			}
		}
		// The bounding set allows only ICMP and binding privileged ports.
		if !regexp.MustCompile(`(?m)^CapabilityBoundingSet=CAP_NET_RAW CAP_NET_BIND_SERVICE\s*$`).MatchString(u) {
			t.Errorf("%s: CapabilityBoundingSet must be exactly CAP_NET_RAW CAP_NET_BIND_SERVICE", f)
		}
	}
}

// The container image is built from source in two stages, runs as an
// unprivileged user, keeps its data in a volume and says when it is up.
func TestDockerfileIsMultiStageAndUnprivileged(t *testing.T) {
	d := readRepo(t, "Dockerfile")
	if n := len(regexp.MustCompile(`(?m)^FROM `).FindAllString(d, -1)); n < 2 {
		t.Errorf("the Dockerfile has %d stage(s), want a build stage and a run stage", n)
	}
	for _, want := range []string{"CGO_ENABLED=0", "-trimpath", "USER ", "VOLUME", "EXPOSE 8077", "HEALTHCHECK", "UNAGIKUMA_DATA", "ENTRYPOINT", "UNAGIKUMA_LISTEN"} {
		if !strings.Contains(d, want) {
			t.Errorf("the Dockerfile lacks %s", want)
		}
	}
	if regexp.MustCompile(`(?m)^USER\s+(root|0)\s*$`).MatchString(d) {
		t.Error("the image runs as root")
	}
	gm := readRepo(t, "go.mod")
	m := regexp.MustCompile(`(?m)^go\s+(\d+\.\d+(?:\.\d+)?)\s*$`).FindStringSubmatch(gm)
	if len(m) != 2 {
		t.Fatal("cannot parse Go version from go.mod")
	}
	wantFrom := "FROM golang:" + m[1] + "-alpine"
	if !strings.Contains(d, wantFrom) {
		t.Errorf("Dockerfile build stage does not match go.mod: want %q", wantFrom)
	}
	ign := readRepo(t, ".dockerignore")
	for _, want := range []string{".git", "data"} {
		if !strings.Contains(ign, want) {
			t.Errorf(".dockerignore lacks %s", want)
		}
	}
}

// Every parser of input from outside gets a short fuzz run in CI, so a
// crash on a new kind of input is found before a release, not after.
func TestCIRunsAShortFuzz(t *testing.T) {
	ci := readRepo(t, ".github/workflows/ci.yml")
	if !regexp.MustCompile(`make fuzz\b[^\n]*FUZZTIME=\d+s|FUZZTIME=\d+s[^\n]*make fuzz`).MatchString(ci) {
		t.Error("ci.yml does not run `make fuzz` with a short FUZZTIME")
	}
}

// The amd64 archives must run on any x86-64 machine: the release script pins
// the baseline instruction level and drops what the build host carries for
// every other architecture.
func TestReleaseBuildsPinTheBaselineAMD64Level(t *testing.T) {
	d := readRepo(t, "scripts/dist.sh")
	if !strings.Contains(d, "GOAMD64=v1") {
		t.Error("scripts/dist.sh does not pin GOAMD64=v1 for the amd64 archives")
	}
	if !strings.Contains(d, "unset GOAMD64") {
		t.Error("scripts/dist.sh lets the build host's GOAMD64 leak into the other architectures")
	}
}

// No container image is published for now: there is no image-publishing
// workflow, and the user-facing Docker instructions build locally instead
// of pulling a published image.
func TestNoPublishedDockerImageIsClaimed(t *testing.T) {
	if _, err := os.Stat("../../.github/workflows/docker.yml"); !os.IsNotExist(err) {
		t.Error(".github/workflows/docker.yml exists: image publishing is off for now")
	}
	for _, f := range []string{"README.md", "docs/manual.md", "compose.yaml", "Dockerfile"} {
		s := readRepo(t, f)
		if strings.Contains(s, "ghcr.io") || strings.Contains(s, "docker pull") || strings.Contains(s, "docker compose pull") {
			t.Errorf("%s still tells users to pull a published image", f)
		}
	}
	if c := readRepo(t, "compose.yaml"); !strings.Contains(c, "build: .") {
		t.Error("compose.yaml does not build the local image")
	}
}
