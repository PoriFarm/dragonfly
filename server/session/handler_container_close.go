package session

import (
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// ContainerCloseHandler handles the ContainerClose packet.
type ContainerCloseHandler struct{}

// Handle ...
func (h *ContainerCloseHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.ContainerClose)

	if pk.WindowID != 0xff {
		if s.closeReported(tx, pk.WindowID) {
			c.MoveItemsToInventory()
			return nil
		}
		if s.closingWindow.Load() == 0 {
			// The client finished closing the container the server closed: what waited for it runs.
			defer s.containerClosed(tx)
		}
	}
	c.MoveItemsToInventory()

	var containerType byte
	switch pk.WindowID {
	case 0:
		// Closing of the normal inventory.
		s.invOpened = false
	case byte(s.openedWindowID.Load()):
		containerType = byte(s.openedContainerID.Load())
		s.closeCurrentContainer(tx, true)
	case 0xff:
		// Sent when an inventory/container is opened at the same time as chat.
		s.invOpened = false
		if s.keepPendingContainer(tx) || s.retryRefusedContainer() {
			return nil
		}
		if s.containerOpened.Load() {
			// The client never showed the container, so it will not report it closed: waiting for
			// that report held the next menu for maxCloseWait (1.5s) every time.
			s.closeCurrentContainer(tx, true)
		}
		return nil
	default:
		containerType = pk.ContainerType
	}
	s.writePacket(&packet.ContainerClose{
		WindowID:      pk.WindowID,
		ContainerType: containerType,
	})
	return nil
}
