package creative

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
)

func TestRegisterGroupKeepsOneGroupPerName(t *testing.T) {
	creativeMu.Lock()
	saved := creativeGroups
	creativeGroups = nil
	creativeMu.Unlock()
	defer func() {
		creativeMu.Lock()
		creativeGroups = saved
		creativeMu.Unlock()
	}()

	RegisterGroup(Group{Category: EquipmentCategory(), Name: "itemGroup.name.shovel"})
	RegisterGroup(Group{Category: EquipmentCategory(), Name: "itemGroup.name.shovel", Icon: item.NewStack(item.Stick{}, 1)})
	RegisterGroup(Group{Category: EquipmentCategory(), Name: "itemGroup.name.shovel", Icon: item.NewStack(item.Apple{}, 1)})
	g := Groups()
	if len(g) != 1 {
		t.Fatalf("groups %d, want 1", len(g))
	}
	if _, ok := g[0].Icon.Item().(item.Stick); !ok {
		t.Fatalf("icon %v, want the first icon given", g[0].Icon)
	}
}
