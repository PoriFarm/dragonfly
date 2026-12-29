package session

import (
	"fmt"
	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"time"
)

// virtualContainer exists only on the session owner's world goroutine. Fake
// chest blocks are sent to this client alone and never placed in the world.
type virtualContainer struct {
	pos   []cube.Pos
	world *world.World
	token int64
	ready bool
	// acked is set once the client answered the latency request; requested is when the menu was
	// asked for, which bounds the wait for the client to close the previous container.
	acked     bool
	requested time.Time
	// opened is when ContainerOpen was last sent and retries how often the client refused it.
	opened              time.Time
	retries             int
	close, afterRequest func(*world.Tx)
	// used is set once the player pressed something in the menu: the client did show it.
	used bool
	// previous is the window ID + 1 of the container closed for this menu until the client reports it
	// closed, and closeWait how long the menu waits for that before it is sent all the same.
	previous  uint32
	closeWait time.Duration
	// resent is set once the menu was sent again because that report came after it (lateClose).
	resent bool
	// syncToken is the latency request of SyncVirtualContainer that synced waits for.
	syncToken int64
	synced    func(*world.Tx)
	// replacing is set while RewriteVirtualContainer writes the slots, which are then sent as one.
	replacing bool
}

// virtualContainerFallback opens a menu whose latency answer never came. maxCloseWait and seenCloseWait
// bound how long a menu waits for the client to report the previous container closed. It reports a
// container it showed, but only when it is done closing it: 0.5s after the request for a light window,
// 1.9s for a heavy one (2026-12-25 실측). A menu sent before that is refused or, just at the end, lost
// without a word, so for a container the player had used the menu waits as long as it takes. One
// that was never on the screen is never reported, and waiting for it only kept the player waiting.
const (
	virtualContainerFallback = 500 * time.Millisecond
	maxCloseWait             = 500 * time.Millisecond
	seenCloseWait            = 4 * time.Second
)

// openWaitingVirtualContainer opens the pending menu once both the latency answer came and the
// previous container is closed client-side.
func (s *Session) openWaitingVirtualContainer(tx *world.Tx) {
	if menu := s.virtualContainer; menu != nil && !menu.ready && menu.acked && s.closingWindow.Load() == 0 {
		s.openVirtualContainerReady(tx, menu)
	}
}

// fallbackVirtualContainer opens menu after the fallback delay, waiting longer (up to maxCloseWait
// from the request) while the client is still closing the previous container.
func (s *Session) fallbackVirtualContainer(menu *virtualContainer, after time.Duration) {
	time.AfterFunc(after, func() {
		menu.world.Do(func(tx *world.Tx) {
			select {
			case <-s.closeBackground:
				return
			default:
			}
			if s.virtualContainer != menu || menu.ready {
				return
			}
			if s.closingWindow.Load() != 0 && time.Since(menu.requested) < menu.closeWait {
				s.fallbackVirtualContainer(menu, 100*time.Millisecond)
				return
			}
			s.closingWindow.Store(0)
			s.openVirtualContainerReady(tx, menu)
		})
	})
}

func (s *Session) OpenVirtualContainer(tx *world.Tx, pos cube.Pos, title string, inv *inventory.Inventory, close, afterRequest func(*world.Tx)) error {
	if inv.Size() != 27 && inv.Size() != 54 {
		return fmt.Errorf("virtual chest requires 27 or 54 slots")
	}
	s.closeCurrentContainer(tx, false)
	menu := &virtualContainer{pos: []cube.Pos{pos}, world: tx.World(), token: -time.Now().UnixNano(), requested: time.Now(), close: close, afterRequest: afterRequest,
		previous: s.closingWindow.Load(), closeWait: maxCloseWait}
	if menu.previous != 0 && s.closingSeen {
		menu.closeWait = seenCloseWait
	}
	if inv.Size() == 54 {
		menu.pos = append(menu.pos, pos.Side(cube.FaceEast))
	}
	s.virtualContainer = menu
	s.nextWindowID()
	s.containerOpened.Store(true)
	s.openedWindow.Store(inv)
	s.openedPos.Store(&pos)
	s.openedContainerID.Store(uint32(protocol.ContainerTypeContainer))
	for i, p := range menu.pos {
		chest := block.NewChest()
		chest.Facing, chest.CustomName = cube.North, title
		s.ViewBlockUpdate(p, chest, 0)
		data := chest.EncodeNBT()
		data["x"], data["y"], data["z"] = int32(p.X()), int32(p.Y()), int32(p.Z())
		if len(menu.pos) == 2 {
			pair := menu.pos[1-i]
			data["pairx"], data["pairz"] = int32(pair.X()), int32(pair.Z())
			data["pairlead"] = byte(1 - i)
		}
		s.writePacket(&packet.BlockActorData{Position: protocol.BlockPos{int32(p.X()), int32(p.Y()), int32(p.Z())}, NBTData: data})
	}
	inv.SlotFunc(func(slot int, _, after item.Stack) {
		if s.virtualContainer == menu && menu.ready && !menu.replacing {
			s.ViewSlotChange(slot, after)
		}
	})
	// Wait for the client to process the fake block before sending ContainerOpen.
	s.writePacket(&packet.NetworkStackLatency{Timestamp: menu.token, NeedsResponse: true})
	// Some proxies consume latency responses. Keep the acknowledgement fast
	// path, but do not leave a menu permanently pending behind such a proxy.
	s.fallbackVirtualContainer(menu, virtualContainerFallback)
	return nil
}

func (s *Session) closeVirtualContainer(tx *world.Tx, clientRequested bool) bool {
	menu := s.virtualContainer
	if menu == nil {
		return false
	}
	s.virtualContainer = nil
	inv := s.openedWindow.Load()
	inv.SlotFunc(func(int, item.Stack, item.Stack) {})
	if s.closeWindow(clientRequested) && !clientRequested {
		s.closingSeen = menu.used
	}
	if tx.World() == menu.world {
		for _, pos := range menu.pos {
			s.ViewBlockUpdate(pos, tx.Block(pos), 0)
		}
	}
	if menu.close != nil {
		menu.close(tx)
	}
	return true
}

// maxRefusedOpens bounds how often a menu the client refused is sent again: 20, as the wiki's chest
// UI table has it, since one latency round trip (about 0.1s) is shorter than the chat closing.
// refusedOpenWindow is how soon after ContainerOpen a ContainerClose(255) counts as a refusal.
const (
	maxRefusedOpens   = 20
	refusedOpenWindow = time.Second
)

// retryRefusedContainer handles a ContainerClose(255) that answers the menu just opened. The client
// refuses a container that arrives while another screen, such as the chat a command was typed in,
// is still closing (2026-11-19: the first /설정 after typing it never opened). As the wiki's chest UI
// notes (server-ui/chest-ui 4) put it, a 255 within a second of the open is that case: the menu is
// sent again after a NetworkStackLatency round trip, which the client answers once it has handled
// the close. A later 255 closes the menu. It reports whether the refusal was handled.
func (s *Session) retryRefusedContainer() bool {
	menu := s.virtualContainer
	if menu != nil && menu.ready && menu.resent && time.Since(menu.opened) <= refusedOpenWindow {
		// Sent a second time to a client done closing: it refuses that because the first is up after all.
		return true
	}
	if menu == nil || !menu.ready || menu.retries >= maxRefusedOpens || time.Since(menu.opened) > refusedOpenWindow {
		return false
	}
	menu.retries++
	menu.ready, menu.acked = false, false
	menu.token = -time.Now().UnixNano()
	s.writePacket(&packet.NetworkStackLatency{Timestamp: menu.token, NeedsResponse: true})
	s.fallbackVirtualContainer(menu, virtualContainerFallback)
	return true
}

// keepPendingContainer handles a ContainerClose(255) that arrives while a menu still waits to be
// opened. The client has not been sent that menu yet, so the 255 is about the container before it:
// closing on it dropped the new menu and left the player with no screen. It counts as the report
// the menu waits for; if the client is in fact still closing, it refuses the open and
// retryRefusedContainer sends it again. It reports whether a menu was waiting.
func (s *Session) keepPendingContainer(tx *world.Tx) bool {
	menu := s.virtualContainer
	if menu == nil || menu.ready {
		return false
	}
	if menu.closeWait == seenCloseWait && s.closingWindow.Load() != 0 {
		return true // the report itself is still to come
	}
	s.closingWindow.Store(0)
	s.openWaitingVirtualContainer(tx)
	return true
}

// closeReported handles the client's report that it closed window id, which the server had closed. It
// opens the menu that waited for it and runs what WhenContainerClosed was given. It reports whether the
// report was one of a container already given up on, which needs no answer: answered after the next
// menu was sent, the answer closed that menu.
func (s *Session) closeReported(tx *world.Tx, id byte) (late bool) {
	menu := s.virtualContainer
	if s.closingWindow.CompareAndSwap(uint32(id)+1, 0) {
		if menu != nil {
			menu.previous = 0
		}
		return false
	}
	if menu == nil || menu.previous != uint32(id)+1 {
		return false
	}
	menu.previous = 0
	if menu.ready && !menu.resent && !menu.used {
		// The menu was sent while the client was still closing the one before and may be lost. It is sent
		// once more, whether or not it is: only its ContainerOpen, so nothing the player did runs twice.
		menu.ready, menu.acked, menu.resent = false, false, true
		menu.token = -time.Now().UnixNano()
		s.writePacket(&packet.NetworkStackLatency{Timestamp: menu.token, NeedsResponse: true})
		s.fallbackVirtualContainer(menu, virtualContainerFallback)
	}
	return true
}

// containerClosed runs what waited for the client to be done closing.
func (s *Session) containerClosed(tx *world.Tx) {
	waiting := s.afterClosing
	s.afterClosing = nil
	for _, f := range waiting {
		f(tx)
	}
	s.openWaitingVirtualContainer(tx)
}

// WhenContainerClosed runs f as soon as the client reports the container the server just closed as
// closed, when it takes a new window or form again. With no container closing f runs at once, and with
// no report after a while.
func (s *Session) WhenContainerClosed(tx *world.Tx, f func(*world.Tx)) {
	if s.closingWindow.Load() == 0 {
		f(tx)
		return
	}
	done := false
	once := func(tx *world.Tx) {
		if !done {
			done = true
			f(tx)
		}
	}
	s.afterClosing = append(s.afterClosing, once)
	wait := maxCloseWait
	if s.closingSeen {
		wait = seenCloseWait
	}
	w, closing := tx.World(), s.closingWindow.Load()
	time.AfterFunc(wait, func() {
		select {
		case <-s.closeBackground:
			return
		default:
		}
		w.Do(func(tx *world.Tx) {
			if !done {
				s.closingWindow.CompareAndSwap(closing, 0) // given up on
			}
			once(tx)
		})
	})
}

// RewriteVirtualContainer runs f, which writes slots of the open menu, and sends the client all the slots
// in one packet. Sent one by one the client redraws between them: it showed the title of one screen over
// the rows of another for a second (2026-12-25 실측).
func (s *Session) RewriteVirtualContainer(f func()) {
	menu := s.virtualContainer
	if menu == nil {
		f()
		return
	}
	menu.replacing = true
	f()
	menu.replacing = false
	if menu.ready {
		s.sendInv(s.openedWindow.Load(), s.openedWindowID.Load())
	}
}

// SyncVirtualContainer runs f when the client answers that it has handled everything sent of the open menu
// so far, or of the menu once it is opened if it still waits for that. A client busy drawing answers late, up
// to seconds; one that never does never has f run.
func (s *Session) SyncVirtualContainer(tx *world.Tx, f func(*world.Tx)) {
	menu := s.virtualContainer
	if menu == nil {
		f(tx)
		return
	}
	menu.syncToken, menu.synced = 0, f
	if menu.ready {
		s.syncVirtualContainer(menu)
	}
}

// syncVirtualContainer asks the client for the answer menu.synced waits for.
func (s *Session) syncVirtualContainer(menu *virtualContainer) {
	menu.syncToken = -time.Now().UnixNano()
	s.writePacket(&packet.NetworkStackLatency{Timestamp: menu.syncToken, NeedsResponse: true})
}

type virtualContainerLatencyHandler struct{}

func (*virtualContainerLatencyHandler) Handle(pk packet.Packet, s *Session, tx *world.Tx, _ Controllable) error {
	response := pk.(*packet.NetworkStackLatency)
	if s.arrival.answered(response.Timestamp, time.Now()) {
		return nil
	}
	menu := s.virtualContainer
	if menu != nil && menu.syncToken != 0 && latencyAnswers(response.Timestamp, menu.syncToken) {
		f := menu.synced
		menu.syncToken, menu.synced = 0, nil
		f(tx)
		return nil
	}
	if menu == nil || menu.ready || !latencyAnswers(response.Timestamp, menu.token) {
		return nil
	}
	menu.acked = true
	s.openWaitingVirtualContainer(tx)
	return nil
}

// latencyAnswers reports whether a NetworkStackLatency reply answers the request carrying token. The
// 1.26.6x client replies at once but with the timestamp multiplied by 1,000,000 (wrapping, as int64)
// and NeedsResponse still set, so the exact match never held and every menu waited for the 500ms
// fallback (measured 2026-11-18). The plain echo is kept for other clients and proxies.
func latencyAnswers(timestamp, token int64) bool {
	return timestamp == token || timestamp == token*1_000_000
}

func (s *Session) openVirtualContainerReady(tx *world.Tx, menu *virtualContainer) {
	if s.virtualContainer != menu || menu.ready {
		return
	}
	if menu.world != tx.World() {
		s.closeVirtualContainer(tx, false)
		return
	}
	menu.ready, menu.opened = true, time.Now()
	pos := menu.pos[0]
	s.writePacket(&packet.ContainerOpen{WindowID: byte(s.openedWindowID.Load()), ContainerType: protocol.ContainerTypeContainer,
		ContainerPosition: protocol.BlockPos{int32(pos.X()), int32(pos.Y()), int32(pos.Z())}, ContainerEntityUniqueID: -1})
	s.sendInv(s.openedWindow.Load(), s.openedWindowID.Load())
	if menu.synced != nil {
		s.syncVirtualContainer(menu)
	}
}
