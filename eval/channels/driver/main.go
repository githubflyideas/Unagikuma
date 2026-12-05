// Drives one Unagikuma channel: zzbench <spec.json> <id> <down|up>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/githubflyideas/unagikuma/internal/notify"
)

func main() {
	var spec map[string]struct {
		Kind string            `json:"kind"`
		Opts map[string]string `json:"opts"`
	}
	b, _ := os.ReadFile(os.Args[1])
	if err := json.Unmarshal(b, &spec); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	c := spec[os.Args[2]]
	down := os.Args[3] == "down"
	m := &notify.Message{Kind: "RECOVERY", Priority: "high", Monitor: "web-01", Title: "web-01", Type: "HTTP", Target: "https://www.example.com/",
		Status: "ok", Reason: "ok", Detail: "200 OK", Count: 1, Max: 3, IncidentID: 7, GlobalIncidentID: "home:e1:7", Time: time.Now(),
		DeliveryID: "d-" + os.Args[3], Lang: "en", Duration: 2 * time.Minute}
	if down {
		m.Kind, m.Status, m.Reason, m.Detail, m.Duration = "PROBLEM", "critical", "conn_refused", "connection refused", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a := (&notify.Sender{}).Send(ctx, notify.Channel{Name: os.Args[2], Kind: c.Kind, Opts: c.Opts}, m)
	if !a.OK {
		fmt.Fprintln(os.Stderr, a.Error)
		os.Exit(1)
	}
}
