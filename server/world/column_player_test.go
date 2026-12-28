package world

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
)

// A player written into a chunk by an older build is dropped quietly and the column is marked
// modified, so the next save removes it; other unknown types are still logged and kept on disk.
func TestColumnFromDropsSavedPlayers(t *testing.T) {
	var buf bytes.Buffer
	w := &World{conf: Config{Log: slog.New(slog.NewTextHandler(&buf, nil))}, scheduledUpdates: newScheduledTickQueue(0)}
	col := w.columnFrom(&chunk.Column{Entities: []chunk.Entity{
		{ID: 1, Data: map[string]any{"identifier": "minecraft:player"}},
	}}, ChunkPos{})
	if len(col.Entities) != 0 || !col.modified || buf.Len() != 0 {
		t.Fatalf("player record: entities=%d modified=%v log=%q", len(col.Entities), col.modified, buf.String())
	}

	buf.Reset()
	col = w.columnFrom(&chunk.Column{Entities: []chunk.Entity{
		{ID: 2, Data: map[string]any{"identifier": "pori:missing"}},
	}}, ChunkPos{})
	if col.modified || !strings.Contains(buf.String(), "unknown entity type") {
		t.Fatalf("unknown type: modified=%v log=%q", col.modified, buf.String())
	}
}

// An entity type taken out on purpose is a line of information; any other unknown one stays an error.
func TestColumnFromTellsRemovedFromUnknown(t *testing.T) {
	var buf bytes.Buffer
	reg := EntityRegistryConfig{Removed: func(name string) bool { return name == "pori:old_chair" }}.New(nil)
	w := &World{conf: Config{Log: slog.New(slog.NewTextHandler(&buf, nil)), Entities: reg}, scheduledUpdates: newScheduledTickQueue(0)}
	col := w.columnFrom(&chunk.Column{Entities: []chunk.Entity{
		{ID: 1, Data: map[string]any{"identifier": "pori:old_chair"}},
		{ID: 2, Data: map[string]any{"identifier": "pori:missing"}},
	}}, ChunkPos{})
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(col.Entities) != 0 || col.modified || len(lines) != 2 || !strings.Contains(lines[0], "level=INFO") || !strings.Contains(lines[1], "level=ERROR") {
		t.Fatalf("entities=%d modified=%v log=%q", len(col.Entities), col.modified, buf.String())
	}
}
