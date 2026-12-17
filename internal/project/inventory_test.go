package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
)

func TestInventorySalesAtomicRevisionAndPrivacy(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	lib, err := (Library{}).SetHolding(Holding{League: "A", Name: "Exalted Orb", Quantity: 100, Unit: .25, Paid: .1, PaidKnown: true})
	if err != nil {
		t.Fatal(err)
	}
	lib, err = lib.SetHolding(Holding{League: "B", Name: "Exalted Orb", Quantity: 8, Unit: 4})
	if err != nil {
		t.Fatal(err)
	}
	it := &parser.Item{Class: "Helmets", BaseType: "Steel Cap", Raw: "never persist", Dropped: []string{"dropped"}, Note: &parser.PriceNote{Currency: "secret"}, Mods: []parser.Mod{{Raw: "raw line"}}}
	lib, err = lib.SetHolding(Holding{League: "A", Item: it, Quantity: 1})
	if err != nil {
		t.Fatal(err)
	}
	lib, err = lib.SnapshotWealth("A", time.Now())
	if err != nil || len(lib.Wealth) != 1 || lib.Wealth[0].Missing != 1 || lib.Wealth[0].Value != 25 {
		t.Fatal(lib.Wealth, err)
	}
	if err = store.SaveLibrary(&lib); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(store.Dir, libraryFile))
	for _, secret := range []string{"never persist", "secret", "raw line", "dropped"} {
		if strings.Contains(string(data), secret) {
			t.Fatal(secret)
		}
	}
	stale := lib
	key := lib.Owned[0].Key()
	if _, err = lib.SellHolding("A", key, 101, 2); err == nil {
		t.Fatal("oversold")
	}
	next, err := lib.SellHolding("A", key, 30, 10)
	if err != nil || len(lib.Sales) != 0 || lib.Owned[0].Quantity != 100 {
		t.Fatal(err)
	}
	if err = store.SaveLibrary(&next); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(store.SaveLibrary(&stale), ErrLibraryStale) {
		t.Fatal("stale edit overwrote sale")
	}
	got, err := store.LoadLibrary()
	if err != nil || got.Stock("A", "exalted orb") != 70 || got.Stock("B", "Exalted Orb") != 8 {
		t.Fatal(got, err)
	}
	if b := got.Balance("A", time.Now()); b.Profit != 7 || b.Value != 17.5 || b.Cost != 7 || b.Unpriced != 1 {
		t.Fatal(b)
	}
	sold, err := got.SellHolding("A", got.Owned[2].Key(), 1, 4)
	if err != nil || len(sold.Owned) != 2 || sold.Sales[1].Estimated != 0 || sold.Balance("A", time.Now()).UnknownSales != 1 {
		t.Fatal(sold, err)
	}
}
