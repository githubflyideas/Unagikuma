// Runs every monitor of a monitors.conf once, as Unagikuma's checks do, and
// prints the verdicts as JSON: {"name": "up"|"down"|"abstain: reason"}.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

func main() {
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	_, cfg, diags := config.Load(os.Args[1], src, config.Options{})
	for _, d := range diags {
		if d.Severity == "error" {
			fmt.Fprintln(os.Stderr, d.Msg)
			os.Exit(2)
		}
	}
	out := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, m := range cfg.Monitors {
		wg.Add(1)
		go func(m *config.Monitor) {
			defer wg.Done()
			v := "config: "
			if spec, err := app.ProbeSpec(m, nil); err != nil {
				v += err.Error()
			} else {
				r := probe.Run(context.Background(), spec)
				switch r.Vote {
				case probe.VoteOK:
					v = "up"
				case probe.VoteFail:
					v = "down"
				default:
					v = "abstain: " + r.Reason
				}
			}
			mu.Lock()
			out[strings.ReplaceAll(m.Name, "_", "-")] = v
			mu.Unlock()
		}(m)
	}
	wg.Wait()
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
