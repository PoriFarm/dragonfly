package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/enchantment"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

type plainHelmet struct{ item.Helmet }

func (plainHelmet) NoNewEnchantments() bool { return true }

type anvilHolder struct {
	dropHolder
	level *int
}

func (a anvilHolder) ExperienceLevel() int     { return *a.level }
func (a anvilHolder) SetExperienceLevel(n int) { *a.level = n }
func (a anvilHolder) GameMode() world.GameMode { return world.GameModeSurvival }

// An anvil that refuses a cosmetic leaves it, the book, the levels and itself as they were.
func TestAnvilRefusesNewEnchantments(t *testing.T) {
	iron := item.Helmet{Tier: item.ArmourTierIron{}}
	protection := item.NewEnchantment(enchantment.Protection, 1)
	book := item.NewStack(item.EnchantedBook{}, 1).WithEnchantments(protection)
	for name, c := range map[string]struct {
		input, material item.Stack
		refused         bool
	}{
		"book":              {item.NewStack(plainHelmet{iron}, 1), book, true},
		"book on enchanted": {item.NewStack(plainHelmet{iron}, 1).WithEnchantments(item.NewEnchantment(enchantment.Unbreaking, 1)), book, true},
		"two of a kind":     {item.NewStack(plainHelmet{iron}, 1), item.NewStack(plainHelmet{iron}, 1).WithEnchantments(protection), true},
		"ordinary helmet":   {item.NewStack(iron, 1), book, false},
	} {
		r := newRevertTest(t)
		_ = r.s.ui.SetItem(anvilInputSlot, c.input)
		_ = r.s.ui.SetItem(anvilMaterialSlot, c.material)
		level, pos := 30, cube.Pos{0, 10, 0}
		r.s.openedPos.Store(&pos)
		r.s.containerOpened.Store(true)
		h := anvilHolder{level: &level}
		h.inv, h.dropped = r.s.inv, &r.dropped
		var err error
		var anvil world.Block
		r.do(func(tx *world.Tx) {
			tx.SetBlock(pos, block.Anvil{}, nil)
			err = r.h.handleRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{&protocol.CraftRecipeOptionalStackRequestAction{}}}, r.s, tx, h)
			anvil = tx.Block(pos)
		})
		if !c.refused {
			if level == 30 {
				t.Errorf("%s: the anvil did nothing: %v", name, err)
			}
			continue
		}
		in, _ := r.s.ui.Item(anvilInputSlot)
		mat, _ := r.s.ui.Item(anvilMaterialSlot)
		if err == nil || level != 30 || !in.Equal(c.input) || !mat.Equal(c.material) || anvil != (block.Anvil{}) {
			t.Errorf("%s: err %v, level %d, input %v, material %v, anvil %v", name, err, level, in, mat, anvil)
		}
	}
}
