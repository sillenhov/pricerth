package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// tooltipWidget renders a tooltipView as a widget tree.
func tooltipWidget(v tooltipView) *gtk.Box {
	root := gtk.NewBox(gtk.OrientationVertical, 3)
	root.AddCSSClass("tip")

	title := label(v.Title, "tip-title", v.RarityClass)
	title.SetEllipsize(pango.EllipsizeEnd)
	title.SetMaxWidthChars(tipTitleChars)
	root.Append(title)
	if v.Base != "" {
		base := label(v.Base, "tip-sub")
		base.SetEllipsize(pango.EllipsizeEnd)
		base.SetMaxWidthChars(tipCharBudget)
		root.Append(base)
	}
	if v.Info != "" {
		root.Append(label(v.Info, "tip-sub"))
	}
	if v.Meta != "" {
		meta := label(v.Meta, "tip-meta")
		meta.SetEllipsize(pango.EllipsizeEnd)
		meta.SetMaxWidthChars(tipCharBudget)
		root.Append(meta)
	}
	if v.Banner != "" {
		banner := label(v.Banner, "tip-banner")
		banner.SetWrap(true)
		banner.SetWrapMode(pango.WrapWordChar)
		banner.SetMaxWidthChars(tipCharBudget)
		root.Append(banner)
	}
	if v.Listed != "" {
		listed := label(v.Listed, "tip-meta")
		listed.SetEllipsize(pango.EllipsizeEnd)
		listed.SetMaxWidthChars(tipCharBudget)
		root.Append(listed)
	}
	if v.Summary != "" {
		root.Append(label(v.Summary, "tip-summary"))
	}

	if v.Slots != "" {
		root.Append(label(v.Slots, "tip-meta"))
	}

	if len(v.Props) > 0 {
		g := gtk.NewGrid()
		g.AddCSSClass("tip-props")
		g.SetColumnSpacing(14)
		g.SetRowSpacing(1)
		for i, p := range v.Props {
			name := label(p.Name, "tip-prop-name")
			name.SetHExpand(true)
			mine := label(p.Mine, "tip-prop-mine")
			mine.SetXAlign(1)
			theirs := label(p.Theirs, "tip-prop-theirs", "diff-"+p.Class)
			theirs.SetXAlign(1)
			g.Attach(name, 0, i, 1, 1)
			g.Attach(mine, 1, i, 1, 1)
			g.Attach(theirs, 2, i, 1, 1)
		}
		root.Append(g)
	}

	if len(v.Mods) > 0 {
		mods := gtk.NewBox(gtk.OrientationVertical, 3)
		mods.AddCSSClass("tip-mods")
		for _, m := range v.Mods {
			text := label(m.Text, "tip-mod", "diff-"+m.Class)
			text.SetWrap(true)
			text.SetWrapMode(pango.WrapWordChar)
			text.SetMaxWidthChars(tipCharBudget)
			if m.Dim {
				text.AddCSSClass("tip-dim")
			}
			if m.Trash {
				text.AddCSSClass("tip-trash")
			}
			mods.Append(text)
			if len(m.Tags) > 0 || m.Delta != "" {
				// Tags and delta on their own line so a mod never needs more than
				// tipCharBudget characters of width.
				line := gtk.NewBox(gtk.OrientationHorizontal, 5)
				for _, t := range m.Tags {
					tag := label(t, "tip-tag")
					switch t {
					case "key":
						tag.AddCSSClass("tip-tag-key")
					case "trash":
						tag.AddCSSClass("tip-tag-trash")
					}
					line.Append(tag)
				}
				delta := label(m.Delta, "tip-delta", "diff-"+m.Class)
				delta.SetXAlign(1)
				delta.SetHExpand(true)
				line.Append(delta)
				mods.Append(line)
			}
		}
		root.Append(mods)
	}
	return root
}
