package inventory

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
)

// A callback that panics halfway leaves the inventory unlocked, and the slots already changed are told.
func TestPanicLeavesInventoryUnlocked(t *testing.T) {
	told := map[int]int{}
	var inv *Inventory
	inv = New(3, func(slot int, _, after item.Stack) {
		_, _ = inv.Item(slot) // as smelters do: it locks
		told[slot] = after.Count()
	})
	stick := item.NewStack(item.Stick{}, 10)
	for i := range 3 {
		_ = inv.SetItem(i, stick)
	}
	catch := func(f func()) {
		defer func() {
			if recover() == nil {
				t.Error("did not panic")
			}
		}()
		f()
	}
	n := 0
	catch(func() {
		_ = inv.RemoveItemFunc(30, func(item.Stack) bool {
			if n++; n == 2 {
				panic("broken comparable")
			}
			return true
		})
	})
	if s, _ := inv.Item(0); !s.Empty() || told[0] != 0 {
		t.Error("the slot changed before the panic was not told", s, told)
	}
	inv.validator = func(item.Stack, int) bool { panic("broken validator") }
	catch(func() { _ = inv.SetItem(0, stick) })
	catch(func() { _, _ = inv.AddItem(item.NewStack(item.Stick{}, 60)) })
	catch(func() { inv.Clear() })
	inv.validator = func(item.Stack, int) bool { return true }
	if n, err := inv.AddItem(item.NewStack(item.Stick{}, 60)); n != 60 || err != nil {
		t.Error(n, err)
	}
	if err := inv.RemoveItem(item.NewStack(item.Stick{}, 80)); err != nil || !inv.Empty() {
		t.Error("80 of 80 left", err, inv.Slots())
	}
	if _, err := inv.AddItem(item.NewStack(item.Stick{}, 200)); err == nil || len(inv.Clear()) != 3 || !inv.Empty() {
		t.Error("full inventory")
	}
}
