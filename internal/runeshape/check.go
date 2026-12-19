package runeshape

import (
	"context"
	"slices"
)

// Badge states displayed before an ask is available.
const (
	CheckGem = "Check gem"
	Checking = "Checking…"
)

// Request is a single price-key press over a displayed gem badge.
// Revalidate the row against the next frame before contacting trade.
type Request struct {
	Target Label
	Lookup func(context.Context, Gem) string
}

// Trade estimates live only while the same panel is open. Key them by
// reward, not by screen position, so a scroll cannot misplace a late ask.
type gemChecks struct {
	active Gem
	ready  chan string
	asks   map[Gem]string
}

func (c *gemChecks) update(ctx context.Context, requests <-chan Request, labels []Label) {
	select {
	case text := <-c.ready:
		c.asks[c.active] = text
		c.active, c.ready = Gem{}, nil
	default:
		if c.ready != nil {
			// Leave the next key press in the single-slot channel. Its
			// row must still be visible when the first lookup finishes.
			requests = nil
		}
	}
	select {
	case req := <-requests:
		g := req.Target.Gem
		if g.Name != "" && req.Lookup != nil && slices.ContainsFunc(labels, func(l Label) bool {
			return l.Y == req.Target.Y && l.Gem == g
		}) {
			if c.asks == nil {
				c.asks = make(map[Gem]string)
			}
			ready := make(chan string, 1)
			c.active, c.ready = g, ready
			go func() { ready <- req.Lookup(ctx, g) }()
		}
	default:
	}
	if c.asks == nil {
		return
	}
	for i, l := range labels {
		if l.Gem.Name == "" {
			continue
		}
		if l.Gem == c.active {
			labels[i].Text = Checking
		} else if ask := c.asks[l.Gem]; ask != "" {
			labels[i].Text = ask
		}
	}
}
