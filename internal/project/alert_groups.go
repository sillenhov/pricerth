package project

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"pricerth/internal/price"
)

// Store only the ID of an explicitly remembered item. Removing its saved
// copy also removes the ability to reopen it through an alert.
type WatchOrigin struct {
	WorkID  string
	Filters []price.FilterChoice
}

func (o *WatchOrigin) valid() bool {
	if o == nil {
		return true
	}
	if len(o.WorkID) != 64 || len(o.Filters) > 64 {
		return false
	}
	if _, err := hex.DecodeString(o.WorkID); err != nil {
		return false
	}
	seen := map[string]bool{}
	for _, f := range o.Filters {
		if len(f.ID) == 0 || len(f.ID) > 512 || seen[f.ID] || !(f.Weight >= 0.5 && f.Weight <= 3) {
			return false
		}
		seen[f.ID] = true
	}
	return true
}
func (w Watch) Visible(now time.Time) bool {
	return w.Unread && !w.SnoozedUntil.After(now) && (!w.Profit || now.Before(w.Alert.Expires) && !w.Paused)
}

// Group only notifications for the same observation and criteria. Different
// buy limits can be crossed by the same quote. Keep each underlying rule.
func GroupAlerts(list []Watch, now time.Time) [][]Watch {
	var groups [][]Watch
	keys := map[string]int{}
	for _, w := range list {
		if !w.Visible(now) {
			continue
		}
		r := w.WatchRule
		r.Target, r.DropFrom = 0, 0
		b, _ := json.Marshal([]any{r, w.Origin, w.Alert.Price, w.Alert.Source, w.Alert.At.UTC().Unix() / 60})
		key := string(b)
		i, ok := keys[key]
		if !ok {
			i = len(groups)
			keys[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], w)
	}
	slices.SortStableFunc(groups, func(a, b []Watch) int { return b[0].Alert.At.Compare(a[0].Alert.At) })
	return groups
}

// Update the visible batch atomically. A newer crossing wins over an old
// window's Dismiss or Snooze command.
func (s Store) ReviewAlerts(group []Watch, until time.Time) (Watchlist, error) {
	return s.watches(func(l *Watchlist) (bool, error) {
		for _, w := range group {
			j := slices.IndexFunc(l.Rules, func(x Watch) bool { return x.ID == w.ID })
			if j < 0 || !l.Rules[j].Alert.At.Equal(w.Alert.At) || l.Rules[j].Alert.Price != w.Alert.Price || !l.Rules[j].Unread || !l.Rules[j].SnoozedUntil.Equal(w.SnoozedUntil) {
				return false, errors.New("Alerts changed. Refresh Activity before continuing.")
			}
			x := &l.Rules[j]
			x.SnoozedUntil = until.UTC()
			x.Pending, x.Unread = !until.IsZero(), !until.IsZero()
		}
		return len(group) > 0, nil
	})
}
