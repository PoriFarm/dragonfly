package session

import (
	"fmt"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"unicode/utf8"
)

// BookEditHandler handles the BookEdit packet.
type BookEditHandler struct{}

// Handle ...
func (b BookEditHandler) Handle(p packet.Packet, s *Session, _ *world.Tx, _ Controllable) error {
	pk := p.(*packet.BookEdit)

	// refuse drops an edit that no longer fits, such as of a book moved or taken while its owner was writing, and
	// shows the client the slot as it is.
	refuse := func(why string) error {
		s.conf.Log.Debug("book edit refused", "slot", pk.InventorySlot, "reason", why)
		if it, err := s.inv.Item(int(pk.InventorySlot)); err == nil {
			s.sendItem(it, int(pk.InventorySlot), protocol.WindowIDInventory)
		}
		return nil
	}

	it, err := s.inv.Item(int(pk.InventorySlot))
	if err != nil {
		return fmt.Errorf("invalid inventory slot index %v", pk.InventorySlot)
	}
	book, ok := it.Item().(item.BookAndQuill)
	if !ok {
		return refuse("no writable book")
	}

	page := int(pk.PageNumber)
	if page >= 50 || page < 0 {
		return refuse("page out of bounds")
	}
	if tooLong(pk.Text, 256) || !utf8.ValidString(pk.Text) {
		return refuse("text too long or not UTF8")
	}

	slot := int(pk.InventorySlot)
	switch pk.ActionType {
	case packet.BookActionReplacePage:
		book = book.SetPage(page, pk.Text)
	case packet.BookActionAddPage:
		if len(book.Pages) >= 50 {
			return refuse("50 pages already")
		}
		if page >= len(book.Pages) && page <= len(book.Pages)+2 {
			book = book.SetPage(page, "")
			break
		}
		if _, ok := book.Page(page); !ok {
			return refuse("page beyond the last")
		}
		book = book.InsertPage(page, pk.Text)
	case packet.BookActionDeletePage:
		if _, ok := book.Page(page); !ok {
			// We break here instead of returning an error because the client can be a page or two ahead in the UI then
			// the actual pages representation server side. The client still sends the deletion indexes.
			break
		}
		book = book.DeletePage(page)
	case packet.BookActionSwapPages:
		if pk.SecondaryPageNumber >= 50 {
			return refuse("page out of bounds")
		}
		_, ok := book.Page(page)
		_, ok2 := book.Page(int(pk.SecondaryPageNumber))
		if !ok || !ok2 {
			// We break here instead of returning an error because the client can try to swap pages that don't exist.
			// This happens as a result of the client being a page or two ahead in the UI then the actual pages
			// representation server side. The client still sends the swap indexes.
			break
		}
		book = book.SwapPages(page, int(pk.SecondaryPageNumber))
	case packet.BookActionSign:
		_ = s.inv.SetItem(slot, it.WithItem(item.WrittenBook{Title: pk.Title, Author: pk.Author, Pages: book.Pages, Generation: item.OriginalGeneration()}))
		return nil
	}
	_ = s.inv.SetItem(slot, it.WithItem(book))
	return nil
}
