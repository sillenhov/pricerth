package price

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"pricerth/internal/modvalue"
)

// DumpPoolEnv names the file a check writes its trade pool to (DumpPool),
// for recording a pool for tests; unset or empty: nothing is written.
const DumpPoolEnv = "PRICERTH_DUMP_POOL"

// poolDump is a recorded pool, in the format of internal/price/testdata/pools/*.json: the
// checked item's summary and the pool's listings, each with the Tried label of the search that
// found it and its age at the check's time. Properties are as printed (the loader scales them to
// 20 % quality, as the summaries do); the derived DPS properties are kept. No seller data: a
// listing's seller key, and anything else of the trade site's about the seller, is not written;
// nor its live trade id (dumpID: a dump becomes a fixture, and nothing in it may lead back to a
// seller).
type poolDump struct {
	Name     string
	Class    string
	Mine     ItemSummary
	Listings []poolDumpListing
}

type poolDumpListing struct {
	ID       string
	Amount   float64
	Currency string
	Divine   float64
	AgeHours float64
	Search   string
	Item     ItemSummary
}

// DumpPool writes r's trade pool (the listings of r.Compared that have
// their item, in order) to path in the format of the recorded pools
// (testdata/pools/*.json), so that a test loads it unchanged. A listing's
// age is counted from r.EstimatedAt (else now); an unknown index time
// reads as age 0. It writes nothing and fails when r has no such listing.
func DumpPool(path string, r *Result) error {
	if r == nil || r.Item == nil || r.Mine == nil {
		return errors.New("price: no checked item to dump a pool of")
	}
	at := r.EstimatedAt
	if at.IsZero() {
		at = time.Now()
	}
	d := poolDump{Name: r.Item.Name, Class: r.Item.Class, Mine: printedSummary(r.Mine)}
	if d.Name == "" {
		d.Name = r.Item.BaseType
	}
	for _, l := range r.Compared {
		if l.Item == nil {
			continue
		}
		age := 0.0
		if !l.Indexed.IsZero() {
			age = at.Sub(l.Indexed).Hours()
		}
		d.Listings = append(d.Listings, poolDumpListing{ID: dumpID(l.ID), Amount: l.Amount, Currency: l.Currency, Divine: l.Divine,
			AgeHours: age, Search: l.search, Item: printedSummary(l.Item)})
	}
	if len(d.Listings) == 0 {
		return errors.New("price: the check has no pool to dump (no compared listing with its item)")
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'))
}

// dumpID is the id a dump writes for a listing's trade id: the first 16 hex
// characters of its SHA-256 (the same id gives the same digits, so a pool's
// listings stay apart); "" stays "".
func dumpID(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])[:16]
}

// DumpPoolFromEnv writes r's pool to the file DumpPoolEnv names, when it is
// set; a failure is reported on w ("pricerth: …").
func DumpPoolFromEnv(r *Result, w io.Writer) {
	path := os.Getenv(DumpPoolEnv)
	if path == "" {
		return
	}
	if err := DumpPool(path, r); err != nil {
		fmt.Fprintf(w, "pricerth: %s: %v\n", DumpPoolEnv, err)
	}
}

// printedSummary is a copy of s with its quality properties as printed at
// its quality (the inverse of atFullQuality, not rounded, so that scaling
// them again gives s's values back).
func printedSummary(s *ItemSummary) ItemSummary {
	c := *s
	c.Props = slices.Clone(s.Props)
	c.Mods = slices.Clone(s.Mods)
	for i, p := range c.Props {
		// A corrupted item's are as they are (B1).
		if _, ok := qualityProps[p.Name]; ok && c.Quality < modvalue.FullQuality && !c.Corrupted {
			c.Props[i].Value = p.Value * float64(100+max(c.Quality, 0)) / (100 + modvalue.FullQuality)
		}
	}
	return c
}
