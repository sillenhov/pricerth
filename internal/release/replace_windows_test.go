package release

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Use a disposable running child to exercise image sharing restrictions.
func TestReplaceRunningImage(t *testing.T) {
	if os.Getenv("PRICERTH_UPDATE_CHILD") == "yes" {
		fmt.Println("ready")
		_, _ = io.ReadAll(os.Stdin)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "app.exe")
	if err = os.WriteFile(target, data, 0700); err != nil {
		t.Fatal(err)
	}
	next, backup := target+".tmp", target+".old.exe"
	if err = os.WriteFile(next, []byte("new"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(target, "-test.run=^TestReplaceRunningImage$")
	cmd.Env = append(os.Environ(), "PRICERTH_UPDATE_CHILD=yes")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); _ = cmd.Wait() }()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatal(line, err)
	}
	if err = replace(target, next, backup); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(backup)
	if err != nil || original.Size() != int64(len(data)) {
		t.Fatal("backup missing", err)
	}
}
