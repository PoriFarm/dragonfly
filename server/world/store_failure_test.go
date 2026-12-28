package world

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
)

type fullProvider struct {
	NopProvider
	full   bool
	stored int
}

func (p *fullProvider) StoreColumn(ChunkPos, Dimension, *chunk.Column) error {
	if p.full {
		return errors.New("disk is full")
	}
	p.stored++
	return nil
}

// A chunk that could not be stored stays loaded: what changed in it is nowhere else.
func TestUnusedChunkStaysUntilStored(t *testing.T) {
	p := &fullProvider{full: true}
	w := Config{Synchronous: true, Provider: p, Log: slog.New(slog.DiscardHandler)}.New()
	pos := ChunkPos{3, 3}
	<-w.exec(func(tx *Tx) { tx.chunk(pos).modified = true })
	<-w.exec(w.closeUnusedChunks)
	if _, ok := w.chunks[pos]; !ok {
		t.Fatal("dropped a chunk that is not stored")
	}
	p.full = false
	<-w.exec(w.closeUnusedChunks)
	if _, ok := w.chunks[pos]; ok || p.stored != 1 {
		t.Errorf("still loaded %v, stored %d times", ok, p.stored)
	}
	_ = w.Close()
}
