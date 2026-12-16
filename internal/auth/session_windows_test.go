package auth

import (
	"strings"
	"testing"
)

func TestExplicitSession(t *testing.T) {
	good := strings.Repeat("a", 32)
	for _, id := range []string{"", " ", "invalid", good + "b", " " + good, good + "\n", good} {
		t.Setenv("PRICERTH_POESESSID", id)
		got, err := GetPOESESSID()
		if id == good {
			if err != nil || got != good {
				t.Error("valid session refused")
			}
		} else if err == nil || got != "" || len(id) > 10 && strings.Contains(err.Error(), id) {
			t.Error("malformed session accepted or echoed")
		}
	}
}
