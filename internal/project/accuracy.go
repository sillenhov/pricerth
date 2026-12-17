package project

import (
	"math"
	"pricerth/internal/price"
	"slices"
	"strings"
)

type Accuracy struct {
	Group                 string
	Count, Within, Misses int
	Error, Bias           float64
}

func (s *Sale) CaptureEstimate(r *price.Result) {
	if r == nil || r.BoundKind != price.BoundNone {
		return
	}
	if c := r.Cohort(); libraryLabel(c.Signature) {
		s.Features = c.Signature
	}
}

func (l Library) Accuracy(league, dimension string) []Accuracy {
	groups := map[string][]float64{}
	for _, s := range l.Sales {
		if s.League != league || s.Estimated <= 0 || s.Received <= 0 {
			continue
		}
		k := s.Class
		switch dimension {
		case "Rolls":
			k = s.Features
		case "Price":
			switch {
			case s.Estimated < 1:
				k = "Under 1 div"
			case s.Estimated < 10:
				k = "1 to under 10 div"
			case s.Estimated < 50:
				k = "10 to under 50 div"
			default:
				k = "50 div or more"
			}
		}
		if strings.TrimSpace(k) == "" {
			continue
		}
		groups[k] = append(groups[k], s.Estimated/s.Received-1)
	}
	var rows []Accuracy
	for name, xs := range groups {
		row := Accuracy{Group: name, Count: len(xs), Bias: median(xs)}
		for i, x := range xs {
			if math.Abs(x) <= .25 {
				row.Within++
			}
			if x > 1 || x < -.5 {
				row.Misses++
			}
			xs[i] = math.Abs(x)
		}
		row.Error = median(xs)
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Accuracy) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Group, b.Group)
	})
	return rows
}
