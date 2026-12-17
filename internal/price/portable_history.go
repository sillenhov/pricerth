package price

import (
	"encoding/hex"
	"errors"
	"math"
	"slices"

	bolt "go.etcd.io/bbolt"
)

// HistorySample is a portable logical row. It contains only fingerprints
// and price evidence, with no account, item text or trade responses.
type HistorySample struct {
	Key, Peer, Search string
	Confidence        Confidence
	Support, Sellers  int
	Time              int64
	Divine            float64
}

func readSamples(b *bolt.Bucket) ([]HistorySample, error) {
	var samples []HistorySample
	err := scanPoints(b, 0, func(o observation) {
		samples = append(samples, HistorySample{Key: o.Key, Peer: o.Peer, Search: o.Search, Confidence: o.Confidence, Support: o.Support, Sellers: o.Sellers, Time: o.Time, Divine: o.Divine})
	})
	return samples, err
}

func HistorySamples(dir string) ([]HistorySample, error) {
	var rows []HistorySample
	err := historyDB(dir, false, func(b *bolt.Bucket) error {
		var e error
		rows, e = readSamples(b)
		return e
	})
	return rows, err
}
func ValidateSamples(rows []HistorySample) error {
	if len(rows) > historyLimit {
		return errors.New("price history exceeds the local limit")
	}
	for i, x := range rows {
		for j, k := range []string{x.Key, x.Peer, x.Search} {
			if j > 0 && k == "" {
				continue
			}
			b, e := hex.DecodeString(k)
			if e != nil || len(b) != 16 || hex.EncodeToString(b) != k {
				return errors.New("invalid history fingerprint")
			}
		}
		if x.Time <= 0 || x.Time > 253402300799 || !validPrice(x.Divine) || x.Sellers < 0 || x.Sellers > math.MaxUint32 || x.Support < 0 || x.Support > 65535 ||
			x.Confidence != "" && x.Confidence != ConfidenceLow && x.Confidence != ConfidenceMedium && x.Confidence != ConfidenceHigh ||
			x.Confidence == "" && (x.Peer != "" || x.Support != 0) {
			return errors.New("invalid price history observation")
		}
		if i > 0 {
			prev := rows[i-1]
			if prev.Time < x.Time || prev.Time == x.Time && prev.Key <= x.Key {
				return errors.New("out of order or duplicate history row")
			}
		}
	}
	return nil
}

// ReplaceSamples compares and replaces inside the same transaction. Any
// intervening check aborts the restore without changing existing points.
func ReplaceSamples(dir string, before, after []HistorySample) error {
	if err := ValidateSamples(after); err != nil {
		return err
	}
	return historyDB(dir, true, func(b *bolt.Bucket) error {
		cur, e := readSamples(b)
		if e != nil {
			return e
		}
		if !slices.Equal(cur, before) {
			return errors.New("price history changed since preview")
		}
		if _, err := prunePoints(b, math.MaxInt64); err != nil {
			return err
		}
		for _, x := range after {
			if err := putPoint(b, observation{Peer: x.Peer, Search: x.Search, Key: x.Key, Support: x.Support, Confidence: x.Confidence, Sellers: x.Sellers, Time: x.Time, Divine: x.Divine}); err != nil {
				return err
			}
		}
		return nil
	})
}
