package runeshape

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func tesseract(ctx context.Context, args ...string) *exec.Cmd {
	exe := "tesseract"
	root := os.Getenv("ProgramFiles")
	if _, err := exec.LookPath(exe); err != nil && filepath.IsAbs(root) {
		exe = filepath.Join(root, "Tesseract-OCR", "tesseract.exe")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
