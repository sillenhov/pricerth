package ui

import (
	"fmt"
	"slices"
	"time"
)

// All series use newest-first observations. The scale spans all pages and
// always starts at zero. Missing days never stand in for observed prices.
type chartView struct {
	daily      bool
	page, pick int
}

type chartPoint struct {
	at    time.Time
	price float64
	note  string
}

type chartBucket struct {
	when             time.Time
	low, high, value float64
	count            int
	note             string
}

func chartData(points []chartPoint, daily bool) []chartBucket {
	var data []chartBucket
	for len(points) > 0 {
		first := points[0]
		when := first.at.Local()
		last := 1
		if daily {
			for last < len(points) {
				at := points[last].at.Local()
				if when.Year() != at.Year() || when.YearDay() != at.YearDay() {
					break
				}
				last++
			}
		}
		b := chartBucket{when: when, count: last, note: first.note, value: first.price, low: first.price, high: first.price}
		if last > 1 {
			prices := make([]float64, last)
			for i, p := range points[:last] {
				prices[i] = p.price
			}
			slices.Sort(prices)
			b.low, b.high = prices[0], prices[last-1]
			b.value = prices[(last-1)/2]/2 + prices[last/2]/2
		}
		data = append(data, b)
		points = points[last:]
	}
	return data
}

func (vm *viewModel) chartRows(v *chartView, points []chartPoint) []formRow {
	bars, detail := vm.chartPanel(v, points)
	return append(bars, detail...)
}

func (vm *viewModel) chartPanel(v *chartView, points []chartPoint) ([]formRow, []formRow) {
	if len(points) == 0 {
		return nil, nil
	}
	if len(points) == 1 {
		p := points[0]
		rows := []formRow{fact(p.at.Local().Format("2 Jan 2006 · 15:04"), sessionAmount(p.price))}
		if p.note != "" {
			rows = append(rows, hint(p.note))
		}
		return rows, nil
	}
	data := chartData(points, v.daily)
	const size = 7
	pages := (len(data)-1)/size + 1
	v.page = min(v.page, pages-1)
	start := size * v.page
	end := min(start+size, len(data))
	if v.pick < start || v.pick >= end {
		v.pick = start
	}
	peak := 0.
	for _, b := range data {
		peak = max(peak, b.value)
	}
	mode := func(daily bool) func() { return func() { *v = chartView{daily: daily}; vm.redraw() } }
	rows := []formRow{buttons(formButton{"Individual samples", mode(false), !v.daily}, formButton{"Daily median", mode(true), v.daily}),
		hint("Newest first · select a row for details · scale 0 to " + sessionAmount(peak))}
	for i := start; i < end; i++ {
		b := data[i]
		stamp := b.when.Format("2 Jan 15:04")
		if v.daily {
			stamp = b.when.Format("2 Jan 2006")
		}
		ratio := 0.
		if peak > 0 {
			ratio = b.value / peak
		}
		value := sessionAmount(b.value)
		rows = append(rows, formRow{kind: "chart", label: stamp, value: value, fraction: ratio, buttons: []formButton{{stamp + " · " + value, func() { v.pick = i; vm.redraw() }, v.pick == i}}})
	}
	if pages > 1 {
		page := func(i int) func() { return func() { v.page = i; v.pick = i * size; vm.redraw() } }
		var nav []formButton
		if start > 0 {
			nav = append(nav, button("Newer", page(v.page-1)))
		}
		if end < len(data) {
			nav = append(nav, button("Older", page(v.page+1)))
		}
		rows = append(rows, buttons(nav...))
	}
	bars := rows
	rows = nil
	b := data[v.pick]
	stamp := b.when.Format("2 Jan 2006 · 15:04 MST")
	if v.daily {
		stamp = b.when.Format("2 Jan 2006") + " · " + plural(b.count, "sample", "samples")
	}
	rows = append(rows, fact(stamp, sessionAmount(b.value)))
	if b.count > 1 {
		rows = append(rows, fact("Low to high", sessionAmount(b.low)+" – "+sessionAmount(b.high)))
		if b.note != "" {
			rows = append(rows, hint("Latest · "+b.note))
		}
	} else if b.note != "" {
		rows = append(rows, hint(b.note))
	}
	if v.pick+1 < len(data) {
		prev := data[v.pick+1].value
		if prev > 0 {
			label := "Change since previous sample"
			if v.daily {
				label = "Change since previous recorded day"
			}
			rows = append(rows, fact(label, fmt.Sprintf("%+.2f%%", 100*(b.value/prev-1))))
		}
	}
	return bars, rows
}
