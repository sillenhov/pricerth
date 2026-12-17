package character

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"strings"
	"testing"
)

const example = `<PathOfBuilding2><Build className="Witch" level="85"><PlayerStat stat="Life" value="1800"/></Build><Items activeItemSet="2">
<Item id="1">Rarity: RARE
Stone Song
Iron Ring
+50 to maximum Life
+12% to all Elemental Resistances
+11% to Fire and Cold Resistances
+4 to all Attributes
+50% to Chaos Resistance while moving
{variant:2}+30 to Dexterity</Item>
<Item id="2">Rarity: MAGIC
Cold Wand
+26% to Cold Resistance</Item>
<ItemSet id="1"><Slot name="Helmet" itemId="1"/></ItemSet>
<ItemSet id="2" weaponSet="3"><Slot name="Ring 2" itemId="1"/><Slot name="Weapon 1" itemId="1"/><Slot name="Weapon 1 Set 3" itemId="2"/></ItemSet>
</Items></PathOfBuilding2>`

func exportCode(raw string) string {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, _ = w.Write([]byte(raw))
	_ = w.Close()
	return base64.URLEncoding.EncodeToString(buf.Bytes())
}
func TestLocalBuildImport(t *testing.T) {
	for _, input := range []string{example, exportCode(example)} {
		p, err := Import(input)
		if err != nil {
			t.Fatal(err)
		}
		v := p.Totals()
		if len(p.Items) != 2 || v["Life"] != 50 || v["Fire Resistance"] != 23 || v["Cold Resistance"] != 49 || v["Chaos Resistance"] != 0 || v["Dexterity"] != 4 || p.Build["Life"] != 1800 {
			t.Fatal(p, v)
		}
		p.Goals["Life"] = 100
		if p.Score() != .5 || p.Swap("Ring 2", Gear{}).Score() != 0 || p.Score() != .5 {
			t.Fatal("score or mutable swap")
		}
	}
}
func TestBadBuild(t *testing.T) {
	for _, in := range []string{"garbage", "<PathOfBuilding/>", "<PathOfBuilding2/>", exportCode(strings.Repeat("x", MaxBuild+2)), strings.Replace(example, `activeItemSet="2"`, `activeItemSet="8"`, 1)} {
		if _, err := Import(in); err == nil {
			t.Fatal("accepted invalid import")
		}
	}
}
func TestGearDefences(t *testing.T) {
	v := ReadGear("test", []string{"+220 to Evasion Rating", "+24 to maximum Energy Shield", "10% increased maximum Life", "35% increased Movement Speed", "Energy Shield: 451"}, map[string]float64{"Evasion Rating": 1439}).Stats
	if v["Energy Shield"] != 451 || v["Life"] != 0 || v["Evasion Rating"] != 1439 || v["Movement Speed"] != 35 {
		t.Fatal(v)
	}
}
