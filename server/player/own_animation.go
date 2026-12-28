package player

import (
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
)

// ViewEntityAnimation plays an animation of e on this player's screen only.
func (p *Player) ViewEntityAnimation(e world.Entity, a world.EntityAnimation) {
	if p.session() != session.Nop {
		p.session().ViewEntityAnimation(e, a)
	}
}
