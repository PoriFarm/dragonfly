package player

import (
	"fmt"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
)

// OpenInventory opens a native chest inventory, retaining native item movement.
// Callbacks run on the player's world owner, after request rollback/commit.
func (p *Player) OpenInventory(title string, inv *inventory.Inventory, close, afterRequest func(*Player)) error {
	if p.session() == session.Nop {
		return fmt.Errorf("player has no session")
	}
	pos := cube.PosFromVec3(p.Position())
	r := p.tx.Range()
	pos[1] = max(r[0], min(r[1]-1, pos[1]-3))
	h := p.H()
	return p.session().OpenVirtualContainer(p.tx, pos, title, inv, ownerCall(h, close), ownerCall(h, afterRequest))
}

// ownerCall is f called with the player of h, if they are in the world by then.
func ownerCall(h *world.EntityHandle, f func(*Player)) func(*world.Tx) {
	if f == nil {
		return nil
	}
	return func(tx *world.Tx) {
		if e, ok := h.Entity(tx); ok {
			f(e.(*Player))
		}
	}
}

// AfterInventoryClosed runs f as soon as the player's client is done closing the inventory that
// CloseInventory just closed, when it takes another window or form again.
func (p *Player) AfterInventoryClosed(f func(*Player)) {
	if p.session() == session.Nop {
		f(p)
		return
	}
	p.session().WhenContainerClosed(p.tx, ownerCall(p.H(), f))
}

// RewriteInventory runs f, which writes slots of the inventory open on the player's screen, and has the
// client show all of it at once.
func (p *Player) RewriteInventory(f func()) {
	if p.session() == session.Nop {
		f()
		return
	}
	p.session().RewriteVirtualContainer(f)
}

// AfterInventoryShown runs f once the player's client answers that it has handled what was written to the
// open inventory so far, which may be seconds later or never.
func (p *Player) AfterInventoryShown(f func(*Player)) {
	if p.session() == session.Nop {
		f(p)
		return
	}
	p.session().SyncVirtualContainer(p.tx, ownerCall(p.H(), f))
}
func (p *Player) CloseInventory() {
	if p.session() != session.Nop {
		p.session().CloseContainer(p.tx)
	}
}

func (p *Player) RefreshCreativeInventory() {
	if p.session() != session.Nop {
		p.session().SendCreativeContent()
	}
}

// TemporaryInventory contains cursor/crafting stacks which are not part of the
// persisted main inventory. Transactional container editors must checkpoint it.
func (p *Player) TemporaryInventory() *inventory.Inventory { return p.ui }
