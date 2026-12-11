package player

import "testing"

// A player must never be written into a saved chunk: no entity registry can read it back.
func TestPlayerNotSavedWithChunk(t *testing.T) {
	var e any = Type
	s, ok := e.(interface{ SaveWithChunk() bool })
	if !ok || s.SaveWithChunk() {
		t.Fatal("player.Type must implement SaveWithChunk() returning false")
	}
}
