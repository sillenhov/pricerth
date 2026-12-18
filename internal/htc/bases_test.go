package htc

import (
	"pricerth/internal/parser"
	"testing"
)

func TestCatalogueBases(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	list := Bases()
	if len(list) < 1000 {
		t.Fatal("incomplete catalogue")
	}
	failed := 0
	for _, b := range list {
		in := &parser.Item{Class: b.Class, BaseType: b.Name, ItemLevel: 82, Rarity: parser.RarityNormal, Advanced: true}
		it, err := e.Read(in)
		if err != nil || it == nil || it.BaseID == "" || it.Craftable() != nil {
			if failed < 5 {
				t.Log(b, err, it)
			}
			failed++
		}
	}
	if failed > 0 {
		t.Fatal(failed, "unknown or unusable bases")
	}
	if BaseName(&parser.Item{BaseType: "Unassailable Ancestral Tiara of the Lightning", Rarity: parser.RarityMagic}) != "Ancestral Tiara" {
		t.Fatal("base mismatch")
	}
}
