package price

import (
	"fmt"
	"math"
	"testing"

	"pricerth/internal/modvalue"
)

// ---- the fit net of the DPS term ----

// corrPool is a synthetic pool of bows for the user's lawBow(500, "") with
// a minor leech line no listing has (a deficit every listing shares): one
// listing per DPS step of 10 in [from, to], its extra rising with its DPS
// (none, then tier 6, 4, 2, 1: DPS and the other units rise together), its
// ask lawValue × (DPS/500)^power × 10^(bMod × (its extra units − the
// leech's)).
func corrPool(from, to, power, bMod float64) []Listing {
	mine := lawBow(500, "")
	mine.Mods = append(mine.Mods, vm("explicit", "explicit.stat_669069897", "Leeches 7% of Physical Damage as Mana", 7, "S1", modvalue.Minor))
	lack := profileOf(mine, "Bows")["stat_669069897"].Units
	dpss := steps(from, to, 10)
	var ls []Listing
	for i, d := range dpss {
		th := lawBow(d, lawExtras[i*len(lawExtras)/len(dpss)])
		extra := profileOf(th, "Bows")["stat_587431675"].Units
		ask := lawValue * math.Pow(d/500, power) * math.Pow(10, bMod*(extra-lack))
		c := compareIn("Bows", mine, th)
		ls = append(ls, Listing{ID: fmt.Sprint(i), Amount: ask, Currency: "divine", Divine: ask, Status: ListingUsed,
			Indexed: poolNow.Add(-6 * 3600e9), Item: th, Cmp: &c})
	}
	return ls
}

// On a correlated pool whose asks follow the model's own DPS law (the power 16 × DPSSlope × ln
// 10 = 9.21) the estimate is within 3 % of the truth with the item in the middle of the pool's
// DPS and at both edges, whatever the other units' slope: the slope of the other units is fitted
// on the asks net of the DPS term (pool.go). Fitted on the raw asks, the DPS part leaks into it
// (×0.93, ×0.50 and ×1.94 at the middle, the dear and the cheap edge).
func TestTwoSlopesCorrelatedPool(t *testing.T) {
	power := DPSSlope * DPSUnits * math.Ln10
	for _, r := range []struct {
		name     string
		from, to float64
	}{
		{"middle (450-550)", 450, 550},
		{"dear edge (400-495: the item dearer than every listing)", 400, 495},
		{"cheap edge (505-600: cheaper than every listing)", 505, 600},
	} {
		for _, bMod := range []float64{0, 0.15, 0.30} {
			e := estimatePoolWith(corrPool(r.from, r.to, power, bMod), "Bows", poolNow, defaultParams())
			if e.Value <= 0 || math.Abs(e.Value/lawValue-1) > 0.03 {
				t.Errorf("%s, other units' slope %.2f: %.4g (%+.1f %%), want %v within 3 %%",
					r.name, bMod, e.Value, (e.Value/lawValue-1)*100, lawValue)
			}
		}
	}
}
