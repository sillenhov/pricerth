//go:build !windows

package auth

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// GetPOESESSID retrieves the POESESSID cookie from Chrome/Chromium
func GetPOESESSID() (string, error) {
	// Try Chrome first, then Chromium
	cookiePaths := []string{
		filepath.Join(os.Getenv("HOME"), ".config", "google-chrome", "Default", "Cookies"),
		filepath.Join(os.Getenv("HOME"), ".config", "chromium", "Default", "Cookies"),
	}

	var cookiePath string
	for _, p := range cookiePaths {
		if _, err := os.Stat(p); err == nil {
			cookiePath = p
			break
		}
	}

	if cookiePath == "" {
		return "", fmt.Errorf("Chrome/Chromium cookie database not found")
	}
	return readPOESESSID(cookiePath, keyringKey)
}

// sessionIDPattern is the only POESESSID form pricerth sends.
var sessionIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// hostHashVersion is the cookie database version (meta.version) from which
// Chrome prefixes decrypted values with sha256(host_key).
const hostHashVersion = 24

// readPOESESSID reads the POESESSID cookie from the Chrome cookie database at
// path. The database is opened read-only in place (Chrome may have it open).
// keyring returns the keyring-derived key for v11 values, or nil if there is
// no keyring entry. The value is never logged or put in an error.
func readPOESESSID(path string, keyring func() []byte) (string, error) {
	db, err := sql.Open("sqlite3", sqliteReadOnlyURI(path))
	if err != nil {
		return "", fmt.Errorf("failed to open cookie database: %w", err)
	}
	defer db.Close()

	var host, value string
	var encryptedValue []byte
	// Only pathofexile.com's own hosts (never e.g. xpathofexile.com); the most
	// recently used cookie first when there are several.
	query := `
		SELECT host_key, value, encrypted_value
		FROM cookies
		WHERE host_key IN ('.pathofexile.com', 'pathofexile.com', 'www.pathofexile.com', '.www.pathofexile.com')
		AND name = 'POESESSID'
		` + cookieOrder(db) + ` LIMIT 1`
	err = db.QueryRow(query).Scan(&host, &value, &encryptedValue)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("POESESSID cookie not found - please log in to pathofexile.com in Chrome")
	}
	if err != nil {
		return "", fmt.Errorf("failed to query cookie: %w", err)
	}

	// Unencrypted cookies keep their value in the plain column.
	plain := []byte(value)
	if len(encryptedValue) > 0 {
		plain, err = decryptChromeValue(encryptedValue, keyring)
		if err != nil {
			return "", fmt.Errorf("failed to decrypt cookie: %w", err)
		}
		plain = stripHostHash(plain, host, cookieDBVersion(db))
	}
	if !sessionIDPattern.Match(plain) {
		return "", fmt.Errorf("POESESSID cookie has an unexpected format (%d bytes); not using it", len(plain))
	}
	return string(plain), nil
}

// cookieOrder is the ORDER BY that puts the most recently used cookie first:
// by last_access_utc, else expires_utc, else creation_utc (the first column
// the cookies table has; Chrome's has all three), ties by host_key.
func cookieOrder(db *sql.DB) string {
	cols := map[string]bool{}
	if rows, err := db.Query(`SELECT name FROM pragma_table_info('cookies')`); err == nil {
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil {
				cols[name] = true
			}
		}
		rows.Close()
	}
	for _, c := range []string{"last_access_utc", "expires_utc", "creation_utc"} {
		if cols[c] {
			return "ORDER BY " + c + " DESC, host_key"
		}
	}
	return "ORDER BY host_key"
}

// sqliteReadOnlyURI is the sqlite URI that opens path read-only without
// taking locks or writing journal files.
func sqliteReadOnlyURI(path string) string {
	esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23", " ", "%20").Replace(path)
	return "file:" + esc + "?mode=ro&immutable=1"
}

// cookieDBVersion returns meta.version, or 0 if it cannot be read.
func cookieDBVersion(db *sql.DB) int {
	var v string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'version'`).Scan(&v); err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return n
}

// stripHostHash removes the sha256(host_key) prefix Chrome adds to decrypted
// values from database version 24 on (or whenever the prefix is that hash).
func stripHostHash(plain []byte, host string, version int) []byte {
	if len(plain) < sha256.Size {
		return plain
	}
	h := sha256.Sum256([]byte(host))
	if version >= hostHashVersion || bytes.Equal(plain[:sha256.Size], h[:]) {
		return plain[sha256.Size:]
	}
	return plain
}

// decryptChromeValue decrypts a Chrome encrypted cookie value on Linux. keyring
// is only called for v11 values.
func decryptChromeValue(encrypted []byte, keyring func() []byte) ([]byte, error) {
	// Check for v10/v11 prefix (Linux Chrome encryption)
	if len(encrypted) < 3 {
		return encrypted, nil
	}

	prefix := string(encrypted[:3])
	if prefix != "v10" && prefix != "v11" {
		// Not encrypted, return as-is
		return encrypted, nil
	}

	k := keyForPrefix(prefix, keyring)

	// The encrypted data starts after the 3-byte prefix
	encryptedData := encrypted[3:]

	// Chrome uses AES-128-CBC with a fixed IV of 16 spaces
	iv := []byte("                ") // 16 spaces

	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	if len(encryptedData) < aes.BlockSize || len(encryptedData)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("encrypted data has an invalid length")
	}

	mode := cipher.NewCBCDecrypter(block, iv)
	decrypted := make([]byte, len(encryptedData))
	mode.CryptBlocks(decrypted, encryptedData)

	// Remove PKCS7 padding
	return pkcs7Unpad(decrypted), nil
}

// keyForPrefix picks the AES key as Chrome on Linux does: "v10" values use
// the fixed "peanuts" key; "v11" values use the keyring key, or "peanuts"
// when there is no keyring entry.
func keyForPrefix(prefix string, keyring func() []byte) []byte {
	if prefix == "v11" {
		if k := keyring(); k != nil {
			return k
		}
	}
	return deriveKey("peanuts")
}

// secretTool and keyringTimeout are variables so tests can use a fake
// secret-tool and a short timeout.
var (
	secretTool = "secret-tool"
	// keyringTimeout bounds all secret-tool lookups together: a locked or
	// hung keyring must not hold up the price check.
	keyringTimeout = 2 * time.Second
)

// keyringKey derives the v11 key from the Chrome (or Chromium) password in
// the system keyring via secret-tool; nil if there is no entry or secret-tool
// does not answer within keyringTimeout.
func keyringKey() []byte {
	ctx, cancel := context.WithTimeout(context.Background(), keyringTimeout)
	defer cancel()
	for _, app := range []string{"chrome", "chromium"} {
		cmd := exec.CommandContext(ctx, secretTool, "lookup", "application", app)
		// Do not wait for children still holding the output pipe once the
		// timeout has killed secret-tool.
		cmd.WaitDelay = 100 * time.Millisecond
		output, err := cmd.Output()
		if err == nil && len(output) > 0 {
			return deriveKey(strings.TrimSpace(string(output)))
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	return nil
}

// deriveKey derives the AES key from the password using PBKDF2
func deriveKey(password string) []byte {
	// Chrome uses PBKDF2 with salt "saltysalt" and 1 iteration
	// This is a simplified version - for production, use crypto/pbkdf2
	salt := []byte("saltysalt")
	iterations := 1
	keyLen := 16

	// Simple PBKDF2 implementation for 1 iteration
	// For 1 iteration, it's essentially just HMAC-SHA1
	return pbkdf2Simple([]byte(password), salt, iterations, keyLen)
}

// pbkdf2Simple is a simplified PBKDF2 for the specific Chrome use case
func pbkdf2Simple(password, salt []byte, iterations, keyLen int) []byte {
	// For Chrome's specific case with 1 iteration, we can use a simpler approach
	// This matches Chrome's behavior
	mac := hmac.New(sha1.New, password)
	mac.Write(salt)
	mac.Write([]byte{0, 0, 0, 1}) // Block number
	result := mac.Sum(nil)

	if keyLen > len(result) {
		keyLen = len(result)
	}
	return result[:keyLen]
}

// pkcs7Unpad removes PKCS7 padding
func pkcs7Unpad(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	padding := int(data[len(data)-1])
	if padding > len(data) || padding > aes.BlockSize {
		return data
	}
	return data[:len(data)-padding]
}
