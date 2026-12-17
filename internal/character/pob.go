package character

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const MaxBuild = 8 << 20

type itemSlot struct {
	Name   string `xml:"name,attr"`
	ID     int    `xml:"itemId,attr"`
	Active string `xml:"active,attr"`
}
type buildXML struct {
	XMLName xml.Name `xml:"PathOfBuilding2"`
	Build   struct {
		Class string `xml:"className,attr"`
		Level string `xml:"level,attr"`
		Stats []struct {
			Name  string `xml:"stat,attr"`
			Value string `xml:"value,attr"`
		} `xml:"PlayerStat"`
	} `xml:"Build"`
	Items struct {
		Active int `xml:"activeItemSet,attr"`
		List   []struct {
			ID   int    `xml:"id,attr"`
			Data string `xml:",chardata"`
		} `xml:"Item"`
		Slots []itemSlot `xml:"Slot"`
		Sets  []struct {
			ID     int        `xml:"id,attr"`
			Weapon int        `xml:"weaponSet,attr"`
			Second bool       `xml:"useSecondWeaponSet,attr"`
			Slots  []itemSlot `xml:"Slot"`
		} `xml:"ItemSet"`
	} `xml:"Items"`
}

var tags = regexp.MustCompile(`\{[^}]*\}`)

func parseGear(raw string) Gear {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(raw), "\r", ""), "\n")
	name := ""
	var useful []string
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if i == 1 {
			name = line
		}
		if strings.Contains(line, "{variant:") || strings.Contains(line, "{range:") || strings.Contains(line, "{custom}") {
			continue
		}
		useful = append(useful, tags.ReplaceAllString(line, ""))
	}
	return ReadGear(name, useful, nil)
}
func Import(input string) (Profile, error) {
	data, err := decodeBuild(input)
	if err != nil {
		return Empty(), err
	}
	return importXML(data)
}
func decodeBuild(input string) ([]byte, error) {
	if len(input) > MaxBuild {
		return nil, fmt.Errorf("build exceeds 8 MiB")
	}
	input = strings.TrimPrefix(strings.TrimSpace(input), "\ufeff")
	data := []byte(input)
	if !strings.HasPrefix(input, "<") {
		code := strings.TrimRight(strings.Join(strings.Fields(input), ""), "=")
		raw, err := base64.RawURLEncoding.DecodeString(code)
		if err != nil {
			return nil, fmt.Errorf("choose a local PoB2 XML file or paste an export code")
		}
		z, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid compressed build")
		}
		defer z.Close()
		data, err = io.ReadAll(io.LimitReader(z, MaxBuild+1))
		if err != nil || len(data) > MaxBuild {
			return nil, fmt.Errorf("invalid or oversized build")
		}
	}
	return data, nil
}
func importXML(data []byte) (Profile, error) {
	p := Empty()
	var doc buildXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return p, fmt.Errorf("expected a Path of Building 2 XML document")
	}
	p.Label = strings.TrimSpace(doc.Build.Class + " " + doc.Build.Level)
	if p.Label == "" {
		p.Label = "Path of Building 2"
	}
	for _, s := range doc.Build.Stats {
		v, err := strconv.ParseFloat(s.Value, 64)
		if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if _, ok := Metrics[s.Name]; ok {
				p.Build[s.Name] = v
			}
		}
	}
	items := map[int]string{}
	for _, x := range doc.Items.List {
		if x.ID > 0 {
			if _, ok := items[x.ID]; ok {
				return p, fmt.Errorf("duplicate equipment ID")
			}
			items[x.ID] = x.Data
		}
	}
	slots, weapon := doc.Items.Slots, 1
	if len(doc.Items.Sets) > 0 {
		active := max(1, doc.Items.Active)
		found := false
		for _, s := range doc.Items.Sets {
			if s.ID == active {
				found = true
				slots = s.Slots
				weapon = max(1, s.Weapon)
				if s.Weapon == 0 && s.Second {
					weapon = 2
				}
				break
			}
		}
		if !found {
			return p, fmt.Errorf("the selected equipment set is missing")
		}
	}
	for _, s := range slots {
		name := s.Name
		if strings.HasPrefix(name, "Weapon ") {
			set := 1
			if strings.HasSuffix(name, " Swap") {
				set = 2
				name = strings.TrimSuffix(name, " Swap")
			}
			if strings.HasSuffix(name, " Set 3") {
				set = 3
				name = strings.TrimSuffix(name, " Set 3")
			}
			if set != weapon {
				continue
			}
		}
		if !ValidSlot(name) || s.ID <= 0 || s.Active == "false" {
			continue
		}
		raw, ok := items[s.ID]
		if !ok {
			return p, fmt.Errorf("a selected item is missing")
		}
		p.Items[name] = parseGear(raw)
	}
	if len(p.Items) == 0 && len(p.Build) == 0 {
		return p, fmt.Errorf("no supported equipped items or character totals in this build")
	}
	return p, p.Validate()
}
