package filelock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIndependentHandlesSerialize(t *testing.T) {
	name := filepath.Join(t.TempDir(), "empty.lock")
	open := func() *os.File {
		t.Helper()
		f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	first, second := open(), open()
	if err := Exclusive(first); err != nil {
		t.Fatal(err)
	}
	entered, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(entered)
		done <- Exclusive(second)
	}()
	<-entered
	select {
	case err := <-done:
		t.Fatalf("second lock returned before release: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	if err := Unlock(first); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("second lock did not proceed after release")
	}
	if err := Unlock(second); err != nil {
		t.Fatal(err)
	}
}
