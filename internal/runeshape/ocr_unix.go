//go:build !windows

package runeshape

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

func tesseract(ctx context.Context, args ...string) *exec.Cmd {
	if _, err := exec.LookPath("tesseract"); err != nil {
		home, err := os.UserHomeDir()
		if err == nil && filepath.IsAbs(home) {
			root := filepath.Join(home, ".local", "share", "pricerth", "ocr")
			cmd := exec.CommandContext(ctx, filepath.Join(root, "bin", "tesseract"), args...)
			cmd.Env = append(cmd.Environ(), "LD_LIBRARY_PATH="+filepath.Join(root, "lib"), "TESSDATA_PREFIX="+filepath.Join(root, "share", "tessdata"))
			return cmd
		}
	}
	return exec.CommandContext(ctx, "tesseract", args...)
}
