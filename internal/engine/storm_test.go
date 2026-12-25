package engine

import (
	"testing"
	"time"
)

// Going through thousands of held notices takes a while. The loop comes by
// after every result, and does other work in between.
func TestHeldNoticesAreNotGoneThroughAfterEveryResult(t *testing.T) {
	e := &Engine{releaseAgain: time.Now().Add(time.Hour), holding: true}
	e.releaseInTurn(time.Now()) // would need an engine that is set up
	if !e.holding {
		t.Fatal("the notices were gone through before their turn")
	}
	e.releaseAgain, e.holding = time.Time{}, false
	e.releaseInTurn(time.Now())
	if d := time.Until(e.releaseAgain); d > 100*time.Millisecond {
		t.Fatalf("the next turn is in %v", d)
	}
}
