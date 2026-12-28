package server

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The lists written once hold every item and block a player was sent before, with the same data.
func TestRegistryListsHoldEverything(t *testing.T) {
	blocks := []protocol.BlockEntry{{Name: "pori:a", Properties: map[string]any{"x": int32(1), "y": "z"}}}
	custom := []protocol.ItemEntry{{Name: "pori:hoe", RuntimeID: -3, ComponentBased: true, Version: 1, Data: map[string]any{"components": map[string]any{"a": int32(1), "b": "c"}}}}
	l := makeRegistryLists(blocks, custom)
	read := func(p protocol.Prepared) map[string]protocol.ItemEntry {
		pk := &packet.ItemRegistry{}
		pk.Marshal(protocol.NewReader(bytes.NewBuffer(bytes.Clone(p)), 0, false))
		m := map[string]protocol.ItemEntry{}
		for _, i := range pk.Items {
			m[i.Name] = i
		}
		return m
	}
	all := read(l.allItems)
	if len(all) != len(vanillaItems)+1 || len(l.items) != len(all) {
		t.Fatalf("%d items, want %d", len(all), len(vanillaItems)+1)
	}
	for name, v := range vanillaItems {
		if got := all[name]; int32(got.RuntimeID) != v.RuntimeID || got.ComponentBased != v.ComponentBased || got.Version != v.Version || len(got.Data) != len(v.Data) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, m := range []map[string]protocol.ItemEntry{all, read(l.customItems)} {
		if !reflect.DeepEqual(m["pori:hoe"], custom[0]) {
			t.Errorf("custom item %+v", m["pori:hoe"])
		}
	}
	if n := len(read(l.customItems)); n != 1 {
		t.Errorf("%d custom items", n)
	}
	var got []protocol.BlockEntry
	protocol.Slice(protocol.NewReader(bytes.NewBuffer(bytes.Clone(l.blocks)), 0, false), &got)
	if !reflect.DeepEqual(got, blocks) {
		t.Errorf("blocks %+v", got)
	}
}
