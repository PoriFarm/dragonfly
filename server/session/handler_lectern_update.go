package session

import (
	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// LecternUpdateHandler handles the LecternUpdate packet, sent when a player interacts with a lectern.
type LecternUpdateHandler struct{}

// Handle ...
func (LecternUpdateHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.LecternUpdate)
	pos := blockPosFromProtocol(pk.Position)
	if !canReach(c, pos.Vec3Middle()) {
		s.refuseBlockEdit(pos, tx, c, "not within reach")
		return nil
	}
	if _, ok := tx.Block(pos).(block.Lectern); !ok {
		s.refuseBlockEdit(pos, tx, c, "no lectern") // broken while it was being read
		return nil
	}
	return c.TurnLecternPage(pos, int(pk.Page))
}
