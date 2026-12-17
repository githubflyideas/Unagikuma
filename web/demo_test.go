package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The static demo (scripts/demo) pretends to be a server. It must look
// like a healthy one to the console, and its notice must not sit on the
// bars the styles pin to the top of the window.
func TestDemoLooksLikeALiveServerAndKeepsTheTopFree(t *testing.T) {
	js, err := os.ReadFile("../scripts/demo/demo.js")
	if err != nil {
		t.Skip("demo sources not present")
	}
	src := string(js)
	i := strings.Index(src, "window.EventSource")
	if i < 0 {
		t.Fatal("demo.js does not stand in for the live stream")
	}
	stream := src[i:]
	if j := strings.Index(stream, "};"); j > 0 {
		stream = stream[:j]
	}
	if !strings.Contains(stream, "onopen") {
		t.Error("the demo's stand-in stream never opens, so the console reports the live feed as off")
	}
	sh, err := os.ReadFile("../scripts/demo/build.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`\.demo-ribbon\{[^}]*\}`).FindString(string(sh))
	if m == "" {
		t.Fatal("no .demo-ribbon rule in build.sh")
	}
	if regexp.MustCompile(`(^|[{;])\s*top:`).MatchString(m) || strings.Contains(m, "inset-block-start") {
		t.Errorf("the demo notice is pinned to the top and covers the styles' top bars: %s", m)
	}
	if strings.Contains(string(sh), `[data-style="retail"] .side{top`) {
		t.Error("build.sh still shifts a style's sidebar around a top banner")
	}
}
