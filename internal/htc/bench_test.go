package htc

import (
	"errors"
	"testing"
)

// Speed is reported, not asserted: go test -run '^$' -bench . ./internal/htc

func BenchmarkNew(b *testing.B) {
	for b.Loop() {
		if _, err := New(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRead(b *testing.B) {
	e := engine(b)
	text := itemText(b, "ring_skull_whorl.txt")
	for b.Loop() {
		if _, err := e.ReadText(text); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkOutcomes times one table, computed afresh each time (Outcomes on a step Steps has not
// cached), on the six-modifier Skull Whorl and on the Rift Eye (two prefixes, three suffixes), where
// the Exalted Orb and the bone have somewhere to add.
func BenchmarkOutcomes(b *testing.B) {
	e := engine(b)
	for _, item := range []string{"ring_skull_whorl.txt", "ring_rift_eye.txt"} {
		it, err := e.ReadText(itemText(b, item))
		if err != nil || it.Craftable() != nil {
			b.Fatalf("%s: %v %v", item, err, it.Craftable())
		}
		steps, err := e.Steps(it)
		if err != nil {
			b.Fatal(err)
		}
		withheld, err := e.Withheld(it)
		if err != nil {
			b.Fatal(err)
		}
		for _, w := range withheld {
			steps = append(steps, w.Step)
		}
		for _, want := range []struct{ currency, strength string }{{"exalt", ""}, {"chaos", ""}, {"desecrate", "preserved"}} {
			s, ok := find(steps, want.currency, want.strength, "")
			if !ok {
				b.Fatalf("%s: no %s", item, want.currency)
			}
			b.Run(item+"/"+s.Name, func(b *testing.B) {
				for b.Loop() {
					it.cache = &outcomeCache{}
					if _, err := e.Outcomes(it, s); err != nil && !errors.Is(err, ErrNoEffect) {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkAllSteps times Steps on a fresh item: every step's table in one interpreter call (htcAll),
// then decoding and checking them in Go. The two halves are timed apart as well.
func BenchmarkAllSteps(b *testing.B) {
	e := engine(b)
	for _, item := range []string{"ring_skull_whorl.txt", "ring_dire_nail.txt"} {
		it, err := e.ReadText(itemText(b, item))
		if err != nil || it.Craftable() != nil {
			b.Fatalf("%s: %v %v", item, err, it.Craftable())
		}
		b.Run(item+"/Steps", func(b *testing.B) {
			for b.Loop() {
				it.cache = &outcomeCache{}
				if _, err := e.Steps(it); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(item+"/interpreter", func(b *testing.B) {
			for b.Loop() {
				if _, err := e.call("htcAll", string(it.state)); err != nil {
					b.Fatal(err)
				}
			}
		})
		out, err := e.call("htcAll", string(it.state))
		if err != nil {
			b.Fatal(err)
		}
		b.Run(item+"/decode+check", func(b *testing.B) {
			b.SetBytes(int64(len(out)))
			for b.Loop() {
				resp, err := decodeResponse("htcAll", out)
				if err != nil {
					b.Fatal(err)
				}
				mods := resp.dict()
				for i := range resp.Steps {
					_, _ = it.build(&resp.Steps[i], mods)
				}
			}
		})
	}
}
