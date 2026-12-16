//go:build !windows

package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testHost    = ".pathofexile.com"
	testSession = "0123456789abcdef0123456789abcdef"
)

// Injected keyring lookups: tests never run secret-tool.
func noKeyring() []byte   { return nil }
func withKeyring() []byte { return deriveKey("keyring-password") }

// encrypt encrypts plain the way Chrome on Linux does: prefix + AES-128-CBC
// (IV of 16 spaces, PKCS#7 padding) with key.
func encrypt(t *testing.T, prefix string, key, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	p := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(p))
	cipher.NewCBCEncrypter(block, []byte("                ")).CryptBlocks(out, p)
	return append([]byte(prefix), out...)
}

// encryptV10 encrypts plain as a "v10" value (fixed "peanuts" key).
func encryptV10(t *testing.T, plain []byte) []byte {
	return encrypt(t, "v10", deriveKey("peanuts"), plain)
}

// cookieDB writes a minimal Chrome cookie database and returns its path.
// version < 0 leaves out the meta table; encrypted == nil adds no
// POESESSID row.
func cookieDB(t *testing.T, dir string, version int, encrypted []byte) string {
	return cookieDBRow(t, dir, version, encrypted, "")
}

// cookieDBRow is cookieDB with the plain value column of the row set too.
func cookieDBRow(t *testing.T, dir string, version int, encrypted []byte, value string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Cookies")
	db, err := sql.Open("sqlite3", strings.TrimSuffix(sqliteReadOnlyURI(path), "?mode=ro&immutable=1")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		// The columns pricerth reads or orders by, as in Chrome's table.
		`CREATE TABLE cookies (creation_utc INTEGER NOT NULL, host_key TEXT NOT NULL, name TEXT NOT NULL,
			value TEXT NOT NULL, encrypted_value BLOB NOT NULL DEFAULT '', path TEXT NOT NULL DEFAULT '/',
			expires_utc INTEGER NOT NULL DEFAULT 0, last_access_utc INTEGER NOT NULL DEFAULT 0)`,
		`INSERT INTO cookies (creation_utc, host_key, name, value, encrypted_value)
			VALUES (1, 'www.example.com', 'POESESSID', '', x'00')`,
	}
	if version >= 0 {
		stmts = append(stmts, `CREATE TABLE meta (key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR)`)
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if version >= 0 {
		if _, err := db.Exec(`INSERT INTO meta (key, value) VALUES ('version', ?), ('last_compatible_version', '22')`, version); err != nil {
			t.Fatal(err)
		}
	}
	if encrypted != nil {
		if _, err := db.Exec(`INSERT INTO cookies (creation_utc, host_key, name, value, encrypted_value, expires_utc, last_access_utc)
			VALUES (2, ?, 'POESESSID', ?, ?, 2, 2)`, testHost, value, encrypted); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func hostHash() []byte {
	h := sha256.Sum256([]byte(testHost))
	return h[:]
}

func TestReadPOESESSID(t *testing.T) {
	junk := bytes.Repeat([]byte{0x9f}, 32)
	cases := []struct {
		name    string
		version int
		plain   []byte
		want    string // "" = error expected
	}{
		{"v24 with host hash", 24, append(hostHash(), testSession...), testSession},
		{"v24 drops any 32-byte prefix", 24, append(junk, testSession...), testSession},
		{"v23 plain value", 23, []byte(testSession), testSession},
		{"v23 with host hash", 23, append(hostHash(), testSession...), testSession},
		{"no meta table", -1, []byte(testSession), testSession},
		{"v24 invalid hex", 24, append(hostHash(), "0123456789ABCDEF0123456789abcdeZ"...), ""},
		{"v24 too short", 24, append(hostHash(), "0123456789abcdef"...), ""},
		{"v23 hash not stripped is invalid", 23, append(junk, testSession...), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := cookieDB(t, t.TempDir(), c.version, encryptV10(t, c.plain))
			got, err := readPOESESSID(path, noKeyring)
			if c.want == "" {
				if err == nil {
					t.Fatalf("got a session id, want an error")
				}
				// Never echo the (possibly secret) value.
				if s := err.Error(); strings.Contains(s, testSession[:8]) || strings.Contains(s, "0123456789") || strings.ContainsRune(s, '\u009f') {
					t.Errorf("error leaks the cookie value: %q", s)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestReadPOESESSIDMissing(t *testing.T) {
	path := cookieDB(t, t.TempDir(), 24, nil)
	if _, err := readPOESESSID(path, noKeyring); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want not found", err)
	}
}

// The database is opened in place, read-only: no copy in TMPDIR, no journal
// or WAL files next to it, and its bytes unchanged. Odd characters in the
// path are escaped for the sqlite URI.
func TestReadPOESESSIDReadOnlyInPlace(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := filepath.Join(t.TempDir(), "Chrome Profile #1?x%41")
	path := cookieDB(t, dir, 24, encryptV10(t, append(hostHash(), testSession...)))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	got, err := readPOESESSID(path, noKeyring)
	if err != nil || got != testSession {
		t.Fatalf("got %q, %v", got, err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("cookie database changed")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("files next to the database: %v", entries)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("files in TMPDIR: %v", entries)
	}
}

func TestSQLiteURI(t *testing.T) {
	got := sqliteReadOnlyURI("/home/u/.config/chrome/Profile #1/a?b%c")
	want := "file:/home/u/.config/chrome/Profile%20%231/a%3fb%25c?mode=ro&immutable=1"
	if got != want {
		t.Errorf("uri = %q, want %q", got, want)
	}
}

// Chrome on Linux: v10 values always use the "peanuts" key, v11 values the
// keyring key (or "peanuts" when there is no keyring entry).
func TestReadPOESESSIDKeyByPrefix(t *testing.T) {
	plain := append(hostHash(), testSession...)
	cases := []struct {
		name      string
		encrypted []byte
		keyring   func() []byte
		ok        bool
	}{
		{"v10 with a keyring configured", encryptV10(t, plain), withKeyring, true},
		{"v10 without keyring", encryptV10(t, plain), noKeyring, true},
		{"v11 with keyring", encrypt(t, "v11", withKeyring(), plain), withKeyring, true},
		{"v11 without keyring falls back to peanuts", encrypt(t, "v11", deriveKey("peanuts"), plain), noKeyring, true},
		{"v11 with the wrong key", encrypt(t, "v11", deriveKey("peanuts"), plain), withKeyring, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := cookieDB(t, t.TempDir(), 24, c.encrypted)
			got, err := readPOESESSID(path, c.keyring)
			if c.ok && (err != nil || got != testSession) {
				t.Fatalf("got %q, %v", got, err)
			}
			if !c.ok && err == nil {
				t.Fatalf("got a session id from the wrong key")
			}
		})
	}
}

// An unencrypted cookie is read from the plain value column, validated the
// same way, and never has a hash prefix stripped.
func TestReadPOESESSIDPlainValue(t *testing.T) {
	path := cookieDBRow(t, t.TempDir(), 24, []byte{}, testSession)
	if got, err := readPOESESSID(path, noKeyring); err != nil || got != testSession {
		t.Fatalf("got %q, %v", got, err)
	}
	path = cookieDBRow(t, t.TempDir(), 24, []byte{}, "not-a-session-id")
	_, err := readPOESESSID(path, noKeyring)
	if err == nil || strings.Contains(err.Error(), "not-a-session") {
		t.Fatalf("err = %v, want a format error without the value", err)
	}
	path = cookieDBRow(t, t.TempDir(), 24, []byte{}, "")
	if _, err := readPOESESSID(path, noKeyring); err == nil {
		t.Fatal("empty cookie accepted")
	}
}

// openRW opens the test cookie database at path for writing.
func openRW(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", strings.TrimSuffix(sqliteReadOnlyURI(path), "?mode=ro&immutable=1")+"?mode=rw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// addCookie adds a v24 POESESSID row for host holding session.
func addCookie(t *testing.T, db *sql.DB, host, session string, lastAccess, expires int) {
	t.Helper()
	h := sha256.Sum256([]byte(host))
	enc := encryptV10(t, append(h[:], session...))
	if _, err := db.Exec(`INSERT INTO cookies (creation_utc, host_key, name, value, encrypted_value, expires_utc, last_access_utc)
		VALUES (3, ?, 'POESESSID', '', ?, ?, ?)`, host, enc, expires, lastAccess); err != nil {
		t.Fatal(err)
	}
}

const (
	sessionA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sessionB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// Only pathofexile.com's own hosts count: a look-alike domain ending in
// "pathofexile.com" is never read.
func TestReadPOESESSIDExactHost(t *testing.T) {
	path := cookieDB(t, t.TempDir(), 24, nil)
	db := openRW(t, path)
	addCookie(t, db, "xpathofexile.com", sessionA, 9, 9)
	addCookie(t, db, ".evilpathofexile.com", sessionA, 9, 9)
	if _, err := readPOESESSID(path, noKeyring); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want not found (look-alike hosts only)", err)
	}
	for _, host := range []string{".pathofexile.com", "pathofexile.com", "www.pathofexile.com", ".www.pathofexile.com"} {
		path := cookieDB(t, t.TempDir(), 24, nil)
		db := openRW(t, path)
		addCookie(t, db, "xpathofexile.com", sessionA, 9, 9)
		addCookie(t, db, host, sessionB, 1, 1)
		if got, err := readPOESESSID(path, noKeyring); err != nil || got != sessionB {
			t.Errorf("%s: got %q, %v; want the %s cookie", host, got, err, host)
		}
	}
}

// With several POESESSID cookies the most recently used one wins, whatever
// the row order.
func TestReadPOESESSIDMostRecent(t *testing.T) {
	for _, newerFirst := range []bool{true, false} {
		path := cookieDB(t, t.TempDir(), 24, nil)
		db := openRW(t, path)
		if newerFirst {
			addCookie(t, db, "www.pathofexile.com", sessionB, 200, 100)
			addCookie(t, db, ".pathofexile.com", sessionA, 100, 200)
		} else {
			addCookie(t, db, ".pathofexile.com", sessionA, 100, 200)
			addCookie(t, db, "www.pathofexile.com", sessionB, 200, 100)
		}
		if got, err := readPOESESSID(path, noKeyring); err != nil || got != sessionB {
			t.Errorf("newer first %v: got %q, %v; want the last accessed cookie", newerFirst, got, err)
		}
	}
}

// The ORDER BY uses the first of last_access_utc, expires_utc, creation_utc
// the table has.
func TestCookieOrder(t *testing.T) {
	for _, c := range []struct{ columns, want string }{
		{"creation_utc INTEGER, host_key TEXT, expires_utc INTEGER, last_access_utc INTEGER", "ORDER BY last_access_utc DESC, host_key"},
		{"creation_utc INTEGER, host_key TEXT, expires_utc INTEGER", "ORDER BY expires_utc DESC, host_key"},
		{"creation_utc INTEGER, host_key TEXT", "ORDER BY creation_utc DESC, host_key"},
		{"host_key TEXT", "ORDER BY host_key"},
	} {
		db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "c")+"?mode=rwc")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("CREATE TABLE cookies (" + c.columns + ")"); err != nil {
			t.Fatal(err)
		}
		if got := cookieOrder(db); got != c.want {
			t.Errorf("%s: %q, want %q", c.columns, got, c.want)
		}
		db.Close()
	}
}

// fakeSecretTool installs script as secret-tool for the test, with timeout.
func fakeSecretTool(t *testing.T, script string, timeout time.Duration) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret-tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldTool, oldTimeout := secretTool, keyringTimeout
	secretTool, keyringTimeout = path, timeout
	t.Cleanup(func() { secretTool, keyringTimeout = oldTool, oldTimeout })
}

func TestKeyringKey(t *testing.T) {
	fakeSecretTool(t, `[ "$3" = chromium ] && echo keyring-password`, 2*time.Second)
	if got := keyringKey(); !bytes.Equal(got, withKeyring()) {
		t.Errorf("key from chromium entry = %x, want %x", got, withKeyring())
	}
}

// A hung secret-tool (e.g. a locked keyring waiting for a prompt) is given
// up on after keyringTimeout.
func TestKeyringKeyTimeout(t *testing.T) {
	fakeSecretTool(t, "sleep 10", 200*time.Millisecond)
	start := time.Now()
	if got := keyringKey(); got != nil {
		t.Errorf("key = %x, want none", got)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("keyringKey took %v with a 200ms timeout", took)
	}
}
