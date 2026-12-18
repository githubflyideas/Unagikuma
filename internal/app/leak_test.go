package app

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// leakConfig is a configuration with n monitors, named after gen so a
// reload replaces them, with a channel and a policy so failures notify.
func leakConfig(serial, gen, n int) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "@ IN SOA unagikuma. admin.localhost. ( %d 1s 500ms 300ms 1 )\n", 2026102301+serial)
	b.WriteString("$SET engine.first-round-delay=0s suspend.recheck-spread=0s notify.repeat=1m\n")
	b.WriteString("logc    IN CHANNEL log\ndefault IN POLICY chain=logc\n")
	for i := range n {
		fmt.Fprintf(&b, "m%d-%d 1s IN TCP 192.168.%d.%d:80\n", gen, i, 1+i/200, 1+i%200)
	}
	return []byte(b.String())
}

// openFDs counts this process's open files, where the system tells.
func openFDs() (int, bool) {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0, false
	}
	return len(ents), true
}

// settle waits until the goroutines and open files are back to at most
// the given counts plus slack, and reports what it saw last.
func settle(t *testing.T, goroutines, fds int) (int, int) {
	t.Helper()
	var g, f int
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		runtime.GC()
		g = runtime.NumGoroutine()
		f, _ = openFDs()
		if (g <= goroutines+5 && f <= fds+3) || time.Now().After(deadline) {
			return g, f
		}
	}
}

// Starting and stopping the application again and again leaves no
// goroutine or open file behind.
func TestNoLeakAcrossStartStop(t *testing.T) {
	cycle := func() {
		a, fp, _, _ := newApp(t, string(leakConfig(0, 0, 40)))
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()
		for i := range 4 {
			for j := range 40 {
				fp.set(fmt.Sprintf("m0-%d", j), (i+j)%2 == 0)
			}
			time.Sleep(100 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the application did not stop")
		}
	}
	cycle() // the first one starts what lives for the whole process
	baseG, baseF := settle(t, 0, 0)
	for range 5 {
		cycle()
	}
	g, f := settle(t, baseG, baseF)
	if g > baseG+5 {
		t.Errorf("goroutines: %d after five more starts and stops, %d before", g, baseG)
	}
	if _, ok := openFDs(); ok && f > baseF+3 {
		t.Errorf("open files: %d after five more starts and stops, %d before", f, baseF)
	}
}

// Reloading the configuration again and again, each time with other
// monitors that flap between up and down, keeps goroutines, open files
// and the heap where they were after the first reloads.
func TestNoLeakAcrossReloads(t *testing.T) {
	a, fp, _, _ := newApp(t, string(leakConfig(0, 0, 50)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the application did not stop")
		}
	}()
	reload := func(gen int) {
		t.Helper()
		if _, err := a.SaveConfig(leakConfig(gen, gen, 50), "", "test", "reload"); err != nil {
			t.Fatalf("reload %d: %v", gen, err)
		}
		for i := range 3 {
			for j := range 50 {
				fp.set(fmt.Sprintf("m%d-%d", gen, j), (i+j)%2 == 0)
			}
			time.Sleep(60 * time.Millisecond)
		}
	}
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapInuse
	}
	gen := 1
	for ; gen <= 5; gen++ {
		reload(gen)
	}
	baseG, baseF := settle(t, 0, 0)
	baseH := heap()
	for ; gen <= 20; gen++ {
		reload(gen)
	}
	g, f := settle(t, baseG, baseF)
	h := heap()
	if g > baseG+5 {
		t.Errorf("goroutines: %d after 15 more reloads, %d before", g, baseG)
	}
	if _, ok := openFDs(); ok && f > baseF+3 {
		t.Errorf("open files: %d after 15 more reloads, %d before", f, baseF)
	}
	// Generous: the point is a heap that keeps what removed monitors
	// left, which grows with every reload, not the allocator's noise.
	if h > baseH+16<<20 {
		t.Errorf("heap in use: %d MiB after 15 more reloads, %d MiB before", h>>20, baseH>>20)
	}
	if n := len(a.engine.Rows()); n != 50 {
		t.Errorf("the engine holds %d monitors, want 50", n)
	}
}
