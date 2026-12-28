package world

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/df-mc/goleveldb/leveldb"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// A panic in anything the world runs ends that one thing: the world still runs what comes after it, and the log
// names the panic with its stack.
func TestWorldOutlivesPanics(t *testing.T) {
	var out lockedBuffer
	w := Config{Log: slog.New(slog.NewTextHandler(&out, nil))}.New()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	broken := NewEntity(panicEntityType{}, taskTestEntityConfig{})
	ran := make(chan struct{})
	if err := w.Do(func(tx *Tx) {
		tx.AddEntity(broken)
		tx.AfterTicks(1, func(*Tx) { panic("broken timer") })
		tx.AfterTicks(1, func(*Tx) { close(ran) })
	}).Wait(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ran:
	case <-ctx.Done():
		t.Fatal("the timer after a broken one did not run")
	}
	<-w.exec(func(*Tx) { panic("broken transaction") })
	broken.execWorld(func(*Tx, Entity) { panic("broken entity transaction") }, false, nil, nil)
	if err := w.Do(func(*Tx) {}).Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"broken timer", "broken transaction", "broken entity transaction", "guard_test.go", "broken close"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log lacks %q", want)
		}
	}
}

// An entity that panics every tick does not stop the others, is logged once and not 20 times a second, and is
// given up on.
func TestBrokenEntityIsNoLongerTicked(t *testing.T) {
	var out lockedBuffer
	w := Config{Synchronous: true, Log: slog.New(slog.NewTextHandler(&out, nil))}.New()
	defer w.Close()
	brokenTicks.Store(0)
	fineTicks.Store(0)
	w.Do(func(tx *Tx) {
		tx.AddEntity(NewEntity(panicEntityType{}, taskTestEntityConfig{}))
		tx.AddEntity(NewEntity(countEntityType{}, taskTestEntityConfig{}))
	})
	for range 3 * maxTickPanics {
		w.AdvanceTick()
	}
	if brokenTicks.Load() != maxTickPanics || fineTicks.Load() != 3*maxTickPanics {
		t.Errorf("broken entity ticked %d times, the other %d", brokenTicks.Load(), fineTicks.Load())
	}
	if n := strings.Count(out.String(), "broken tick"); n != 1 {
		t.Errorf("logged %d times", n)
	}
}

// One chunk that cannot be saved does not keep the other chunks from being saved when the world closes.
func TestCloseSavesPastBrokenChunk(t *testing.T) {
	p := &brokenProvider{}
	w := Config{Provider: p, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}.New()
	if err := w.Do(func(tx *Tx) {
		for x := range int32(4) {
			tx.chunk(ChunkPos{x, 0}).modified = true
		}
	}).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if p.saved.Load() != 3 {
		t.Errorf("%d chunks saved, want the 3 that can be", p.saved.Load())
	}
}

type brokenProvider struct {
	NopProvider
	saved atomic.Int32
}

func (p *brokenProvider) LoadColumn(ChunkPos, Dimension) (*chunk.Column, error) {
	return nil, leveldb.ErrNotFound
}

func (p *brokenProvider) StoreColumn(pos ChunkPos, _ Dimension, _ *chunk.Column) error {
	if pos == (ChunkPos{1, 0}) {
		panic("broken chunk")
	}
	p.saved.Add(1)
	return nil
}

var brokenTicks, fineTicks atomic.Int32

type tickTestEntity struct {
	h      *EntityHandle
	broken bool
}

func (e tickTestEntity) Close() error {
	if e.broken {
		panic("broken close")
	}
	return nil
}
func (e tickTestEntity) H() *EntityHandle        { return e.h }
func (e tickTestEntity) Position() mgl64.Vec3    { return mgl64.Vec3{} }
func (e tickTestEntity) Rotation() cube.Rotation { return cube.Rotation{} }
func (e tickTestEntity) UUID() uuid.UUID         { return e.h.id }
func (e tickTestEntity) Tick(*Tx, int64) {
	if e.broken {
		brokenTicks.Add(1)
		panic("broken tick")
	}
	fineTicks.Add(1)
}

type panicEntityType struct{ taskTestEntityType }

func (panicEntityType) Open(_ *Tx, h *EntityHandle, _ *EntityData) Entity {
	return tickTestEntity{h: h, broken: true}
}

type countEntityType struct{ taskTestEntityType }

func (countEntityType) Open(_ *Tx, h *EntityHandle, _ *EntityData) Entity {
	return tickTestEntity{h: h}
}

// However many different panics there are, the log stays small.
func TestPanicLogIsBounded(t *testing.T) {
	var out lockedBuffer
	w := Config{Synchronous: true, Log: slog.New(slog.NewTextHandler(&out, nil))}.New()
	defer w.Close()
	for i := range 500 {
		w.guardBlock("block tick", cube.Pos{i, 0, 0}, func() { panic(i) })
	}
	if n := strings.Count(out.String(), "world callback panicked"); n != guardLogMax {
		t.Errorf("logged %d times", n)
	}
	if !strings.Contains(out.String(), "pos=") {
		t.Error("the log does not say where")
	}
}
