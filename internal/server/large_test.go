package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// What is worked out again after every change of the configuration may take
// no more than one pass through it, or a large installation stands still.
func TestLargeFileIsReadInOnePass(t *testing.T) {
	var b strings.Builder
	b.WriteString("$FILE revision=1 interval=1m retry=15s timeout=5s attempts=3\n")
	for i := range 5000 {
		fmt.Fprintf(&b, "m%d IN REDIS 10.0.%d.%d:80 password=${secret:pw%d}\n", i, i/250, i%250+1, i%3)
	}
	f, _ := config.Parse("f", []byte(b.String()))
	start := time.Now()
	refs := secretsOf(f)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("5000 records took %v", d)
	}
	if len(refs) != 5000 || !slices.Equal(refs["m4"], []string{"pw1"}) {
		t.Fatalf("%d records with a secret, m4 has %v", len(refs), refs["m4"])
	}
}
