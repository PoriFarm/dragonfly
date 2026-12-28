package player

import "github.com/df-mc/dragonfly/server/item"

// AllowMerge asks an optional handler whether an anvil or a grindstone may use up the second of two
// stacks to make one.
func (p *Player) AllowMerge(first, second item.Stack) bool {
	if h, ok := p.Handler().(interface {
		HandleMerge(ctx *Context, first, second item.Stack)
	}); ok {
		ctx := NewEventContext(p.tx, p)
		h.HandleMerge(ctx, first, second)
		return !ctx.Cancelled()
	}
	return true
}

// AllowCraft invokes an optional pre-consumption crafting guard.
func (p *Player) AllowCraft(outputs []item.Stack) bool {
	if h, ok := p.Handler().(interface{ HandleCraft(*Context, []item.Stack) }); ok {
		ctx := NewEventContext(p.tx, p)
		h.HandleCraft(ctx, outputs)
		return !ctx.Cancelled()
	}
	return true
}
