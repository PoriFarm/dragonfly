package world

import (
	"context"
	"testing"
	"time"
)

func TestTickTimes(t *testing.T) {
	w := Config{Synchronous: true}.New()
	defer w.Close()
	TakeTickTimes()
	tickTook(w, time.Millisecond)
	tickTook(w, SlowTick)
	tickTook(w, 80*time.Millisecond)
	tickTook(w, 60*time.Millisecond)
	if got := TakeTickTimes(); got.Ticks < 4 || got.Slow != 2 || got.Longest != 80*time.Millisecond || got.World != w.Name() {
		t.Errorf("%+v", got)
	}
	if got := TakeTickTimes(); got.Slow != 0 || got.Longest != 0 {
		t.Errorf("not started over: %+v", got)
	}
}

func TestStalls(t *testing.T) {
	w := New()
	defer w.Close()
	mine := func() (out []Stall) {
		for _, s := range TakeStalls() {
			if s.World == w {
				out = append(out, s)
			}
		}
		return out
	}
	mine()
	w.Do(func(*Tx) { time.Sleep(StallTime + 50*time.Millisecond) })
	if err := w.Do(func(*Tx) {}).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := mine(); len(got) != 1 || got[0].Took < StallTime || got[0].Began.IsZero() {
		t.Errorf("%+v", got)
	}
	if got := mine(); len(got) != 0 {
		t.Errorf("not started over: %+v", got)
	}
}
