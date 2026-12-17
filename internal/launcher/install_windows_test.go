package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuardInstallAndSignIn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(dir, "My menu"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "Local"))
	l, err := locations()
	if err != nil {
		t.Fatal(err)
	}
	if err = SetStartup(true); err == nil {
		t.Fatal("startup before installation")
	}
	if err = os.MkdirAll(filepath.Dir(l.binary), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(l.binary, []byte("other app"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Install(); err == nil {
		t.Fatal("overwrote a foreign installation")
	}
	if err = Uninstall(); err == nil {
		t.Fatal("removed a foreign installation")
	}
	if data, err := os.ReadFile(l.binary); err != nil || string(data) != "other app" {
		t.Fatal(string(data), err)
	}
}
