package engine

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/probe"
)

// A person's check signs in again at once; the check another site asks for
// does not, or three sites with a wrong password would cost each other one
// login after the other.
func TestOnlyACheckByHandRepeatsALogin(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var logins atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("220 mail\r\n"))
			br := bufio.NewReader(c)
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					break
				}
				if strings.HasPrefix(line, "AUTH") {
					logins.Add(1)
					_, _ = c.Write([]byte("535 no\r\n"))
					break
				}
				_, _ = c.Write([]byte("250 ok\r\n"))
			}
			c.Close()
		}
	}()
	spec := probe.Spec{Name: "web", Type: "TCP", Target: l.Addr().String(), Timeout: 5 * time.Second, Opts: map[string]string{"proto": "smtp", "user": "u", "password": t.Name()}}
	c := newClusterEnv(t, clusterCfg(clusterMonitor("m", "a"), "a"))
	c.e.do(func() { c.e.monitors["web"].Probe = spec })
	probe.Run(context.Background(), spec)
	if err := c.e.CheckNow("web"); err != nil {
		t.Fatal(err)
	}
	if probe.Run(context.Background(), spec); logins.Load() != 1 {
		t.Fatalf("%d logins after another site asked, want 1", logins.Load())
	}
	c.e.do(func() { c.e.states["web"].CheckNowAt = time.Time{} })
	if err := c.e.CheckByHand("web"); err != nil {
		t.Fatal(err)
	}
	if probe.Run(context.Background(), spec); logins.Load() != 2 {
		t.Fatalf("%d logins after a check by hand, want 2", logins.Load())
	}
}
