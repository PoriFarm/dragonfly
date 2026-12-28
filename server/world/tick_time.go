package world

import (
	"sync"
	"sync/atomic"
	"time"
)

// SlowTick is how long one tick of a World may take: past it, a World does not reach 20 ticks a second.
const SlowTick = 50 * time.Millisecond

// TickTimes are the ticks of every World together.
type TickTimes struct {
	Ticks, Slow int64
	Longest     time.Duration
	World       string // the World of Longest
}

var tickTimes struct {
	ticks   atomic.Int64
	mu      sync.Mutex
	slow    int64
	longest time.Duration
	world   string
}

// TakeTickTimes returns the ticks since the last call and starts over.
func TakeTickTimes() TickTimes {
	t := &tickTimes
	t.mu.Lock()
	defer t.mu.Unlock()
	out := TickTimes{Ticks: t.ticks.Swap(0), Slow: t.slow, Longest: t.longest, World: t.world}
	t.slow, t.longest, t.world = 0, 0, ""
	return out
}

// StallTime is how long one turn of a World, a tick or anything else it runs, may take before it is kept as a Stall:
// nobody in that World can do anything meanwhile.
const StallTime = time.Second

// Stall is one turn of World that took StallTime or longer.
type Stall struct {
	World *World
	Began time.Time
	Took  time.Duration
}

// maxStalls is how many a server that does not take them keeps.
const maxStalls = 256

var stalls struct {
	mu  sync.Mutex
	all []Stall
}

// TakeStalls returns the stalls of every World since the last call and starts over.
func TakeStalls() []Stall {
	stalls.mu.Lock()
	defer stalls.mu.Unlock()
	out := stalls.all
	stalls.all = nil
	return out
}

func stallTook(w *World, began time.Time) {
	took := time.Since(began)
	if took < StallTime {
		return
	}
	stalls.mu.Lock()
	defer stalls.mu.Unlock()
	if len(stalls.all) < maxStalls {
		stalls.all = append(stalls.all, Stall{World: w, Began: began, Took: took})
	}
}

// tickTook counts one tick of w. Only a slow one takes the lock, which every World shares.
func tickTook(w *World, took time.Duration) {
	t := &tickTimes
	t.ticks.Add(1)
	if took <= SlowTick {
		return
	}
	name := w.Name()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.slow++
	if took > t.longest {
		t.longest, t.world = took, name
	}
}
