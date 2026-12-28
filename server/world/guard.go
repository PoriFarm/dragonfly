package world

import (
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
)

// guardLogInterval is how often the same panic is logged with its stack. A broken block or entity panics every
// tick; the times in between are counted.
const guardLogInterval = 10 * time.Second

// guardLogMax is how many panics are logged in one guardLogInterval, however different they are.
const guardLogMax = 20

// panicLog keeps panics that repeat from flooding the log.
type panicLog struct {
	mu   sync.Mutex
	last map[string]*panicCount
	// since and logged bound the different panics logged in one guardLogInterval, over drops the rest.
	since        time.Time
	logged, over int
}

type panicCount struct {
	at      time.Time
	skipped int
}

// report logs the panic v of what, unless the same one was logged less than guardLogInterval ago.
func (l *panicLog) report(w *World, what string, v any, args ...any) {
	key, now := what+": "+fmt.Sprint(v), time.Now()
	l.mu.Lock()
	c := l.last[key]
	if c != nil && now.Sub(c.at) < guardLogInterval {
		c.skipped++
		l.mu.Unlock()
		return
	}
	if now.Sub(l.since) >= guardLogInterval {
		l.since, l.logged = now, 0
	}
	if l.logged >= guardLogMax {
		l.over++
		l.mu.Unlock()
		return
	}
	l.logged++
	over := l.over
	l.over = 0
	if c == nil {
		if l.last == nil || len(l.last) >= 256 {
			l.last = map[string]*panicCount{}
		}
		c = &panicCount{}
		l.last[key] = c
	}
	skipped := c.skipped
	c.at, c.skipped = now, 0
	l.mu.Unlock()
	w.conf.Log.Error("world callback panicked", append([]any{"what", what, "panic", v, "repeated", skipped, "others not logged", over, "stack", string(debug.Stack())}, args...)...)
}

// guard runs f and logs a panic in it, reporting whether f finished. The owner goroutine runs the world for
// everyone in it, so one broken block, entity or callback must not end it. Nothing f changed is undone, and a
// lock f holds without a deferred unlock stays held: f may not panic between such a pair.
func (w *World) guard(what string, f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			w.panics.report(w, what, r)
		}
	}()
	f()
	return true
}

// guardBlock is guard for what the block at pos does by itself: only this block is skipped, and the log says where
// it is.
func (w *World) guardBlock(what string, pos cube.Pos, f func()) {
	defer func() {
		if r := recover(); r != nil {
			w.panics.report(w, what, r, "pos", pos)
		}
	}()
	f()
}

// Guard runs f and logs a panic in it instead of passing it on, reporting whether f finished. It is for code that
// has to go on after a callback it does not control.
func (tx *Tx) Guard(what string, f func()) bool {
	return tx.w.guard(what, f)
}
