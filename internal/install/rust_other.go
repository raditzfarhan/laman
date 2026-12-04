//go:build !windows

package install

import (
	"errors"
	"os"
	"os/exec"
)

func runStreaming(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// HaveBuildTools is always false off Windows: the C++ Build Tools are a
// Windows-only requirement.
func HaveBuildTools() bool { return false }

func InstallBuildTools() error {
	return errors.New("the C++ Build Tools install only on Windows")
}
