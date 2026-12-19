package ui

import (
	"context"
	"image"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/runeshape"
)

func TestRuneColumnClearsTextAndFitsClient(t *testing.T) {
	origin := image.Pt(-2560, 80)
	for _, h := range []int{760, 1385, 1525, 2287} {
		for _, w := range []int{h * 16 / 9, h * 21 / 9, runeshape.Scale(h, 790)} {
			p := runeshape.Panel{Origin: origin, Height: h, ClientWidth: w}
			column := runeColumn(p).Sub(origin)
			if column.Empty() || column.Min.X <= runeshape.Region(h).Max.X || column.Max.X > w || column.Min.Y != p.Scale(138) || column.Dy() != p.Scale(700) {
				t.Errorf("panel %+v, invalid column %v", p, column)
			}
		}
	}
	for _, p := range []runeshape.Panel{{}, {Height: 1385, ClientWidth: 700}} {
		if !runeColumn(p).Empty() {
			t.Errorf("column outside client %+v", p)
		}
	}
}

func TestRunePriceShortcutOnlyOverGemBadges(t *testing.T) {
	g := runeshape.Gem{Name: "Conductive Runes", Level: 20}
	for _, h := range []int{760, 1525, 2287} {
		panel := runeshape.Panel{Origin: image.Pt(-2120, 70), Height: h, ClientWidth: h * 16 / 9}
		row := runeshape.Label{Y: panel.Scale(208), Text: "Check gem", Gem: g}
		other := runeshape.Label{Y: panel.Scale(266), Text: "Varies"}
		r := runeTargets{panel: panel, labels: []runeshape.Label{row, other}, requests: make(chan runeshape.Request, 1), key: "Super+F"}
		col := runeColumn(panel)
		x, y := col.Min.X+col.Dx()/2, panel.Origin.Y+row.Y
		check := func(ctx context.Context, text string, show func(Check)) {
			t.Fatal("check started without verifying row")
		}
		if r.title() != "Hover badge" || r.text(row) != "Super+F" || r.text(other) != "Varies" {
			t.Fatal(r)
		}
		for _, p := range []image.Point{image.Pt(col.Min.X-1, y), image.Pt(col.Max.X, y), image.Pt(x, col.Min.Y), image.Pt(x, y+panel.Scale(18)), image.Pt(x, panel.Origin.Y+other.Y)} {
			if r.checkAt(p.X, p.Y, check) {
				t.Errorf("claimed ordinary price check at %v", p)
			}
		}
		if !r.checkAt(x, y, check) || len(r.requests) != 1 || (<-r.requests).Target != row {
			t.Fatal("missed gem", h)
		}
	}
}

func TestRuneGemTradeInputAndResult(t *testing.T) {
	for _, g := range []runeshape.Gem{{Name: "Conductive Runes", Level: 20}, {Name: "Conductive Runes"}, {Name: "Concussive Runes", Support: true}} {
		got := checkGem(t.Context(), g, func(ctx context.Context, text string, show func(Check)) {
			it, err := parser.Parse(text)
			if err != nil || !it.IsGem() || it.BaseType != g.Name || it.GemLevel != g.Level || (it.Class == "Support Gems") != g.Support {
				t.Fatalf("invalid gem %q %+v %v", text, it, err)
			}
			updates := make(chan price.Update)
			final := make(chan *price.Result)
			go func() {
				defer close(final)
				updates <- price.Update{}
				close(updates)
				final <- &price.Result{Headline: price.Amount{Value: 1.394, Unit: price.UnitExalted}, Basis: price.BasisAsks}
			}()
			show(Check{Updates: updates, Final: final})
		})
		if got != "≈1.39 ex" {
			t.Error(g, got)
		}
	}
}

func TestRuneGemCheckExpiresWithPanel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	want := runeshape.Gem{Name: "Conductive Runes", Level: 20}
	got := checkGem(ctx, want, func(ctx context.Context, _ string, show func(Check)) {
		show(Check{Final: make(chan *price.Result)})
		cancel()
	})
	if got != "" {
		t.Error(got)
	}
	for _, tc := range []struct {
		res  *price.Result
		want string
	}{
		{nil, "Retry"},
		{&price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade, Err: context.DeadlineExceeded}}}, "Retry"},
		{&price.Result{}, "No quote"},
		{&price.Result{Headline: price.Amount{Value: 4, Unit: price.UnitDivine}, Basis: price.BasisAsks, BoundKind: price.BoundSearch}, "No quote"},
	} {
		got := checkGem(t.Context(), want, func(_ context.Context, _ string, show func(Check)) {
			c := make(chan *price.Result, 1)
			c <- tc.res
			show(Check{Final: c})
		})
		if got != tc.want {
			t.Error(tc, got)
		}
	}
}
