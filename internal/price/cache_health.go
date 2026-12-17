package price

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CacheReport struct {
	Fresh, Expired, Incomplete, Invalid, Skipped int
	Newest                                       time.Time
}

// InspectCache never displays listing identifiers or renews a saved result.
// Bound the work on a large cache and count anything left unchecked.
func InspectCache(dir string, now time.Time) (CacheReport, error) {
	var out CacheReport
	if dir == "" {
		return out, os.ErrNotExist
	}
	root := filepath.Join(dir, "results")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	remaining := int64(32 << 20)
	for _, f := range entries {
		k, ok := strings.CutPrefix(f.Name(), resultFilePrefix())
		if !ok || len(k) != 37 || !strings.HasSuffix(k, ".json") {
			continue
		}
		if _, err := hex.DecodeString(k[:32]); err != nil {
			continue
		}
		info, e := f.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > remaining {
			out.Skipped++
			continue
		}
		remaining -= info.Size()
		b, e := os.ReadFile(filepath.Join(root, f.Name()))
		var item struct {
			Saved     time.Time
			FetchNote string `json:"fetch_note"`
			Status    string
		}
		if e != nil || json.Unmarshal(b, &item) != nil || item.Saved.IsZero() || item.Saved.After(now) || item.Status == "available" {
			out.Invalid++
			continue
		}
		if item.FetchNote != "" {
			out.Incomplete++
		}
		if now.Sub(item.Saved) >= ResultTTL {
			out.Expired++
		} else {
			out.Fresh++
		}
		if item.Saved.After(out.Newest) {
			out.Newest = item.Saved
		}
	}
	return out, nil
}
