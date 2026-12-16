package auth

import (
	"errors"
	"os"
	"regexp"
)

// Windows accepts only an explicit session for this process. No browser
// profiles, key rings or credential stores are accessed.
var sessionIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func GetPOESESSID() (string, error) {
	s := os.Getenv("PRICERTH_POESESSID")
	if !sessionIDPattern.MatchString(s) {
		return "", errors.New("no valid session supplied")
	}
	return s, nil
}
