package install

import (
	"os/exec"
	"errors"
	"fmt"
	"testing"

	"golang.org/x/sys/windows"
)

func TestNeedsElevation(t *testing.T) {
	if !needsElevation(fmt.Errorf("fork/exec: %w", windows.ERROR_ELEVATION_REQUIRED)) {
		t.Error("ERROR_ELEVATION_REQUIRED should need elevation")
	}
	if needsElevation(errors.New("other")) || needsElevation(windows.ERROR_ACCESS_DENIED) {
		t.Error("other errors should not need elevation")
	}
}

func TestHiddenCmdOpensNoConsole(t *testing.T) {
	cmd := hiddenCmd("go", "version")
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 || !cmd.SysProcAttr.HideWindow {
		t.Errorf("SysProcAttr = %+v, want CREATE_NO_WINDOW and HideWindow", cmd.SysProcAttr)
	}
}

func TestRestartRequired(t *testing.T) {
	err := exec.Command("cmd", "/c", "exit 3010").Run()
	if !restartRequired(err) {
		t.Errorf("exit 3010 (%v) should mean restart required", err)
	}
	if restartRequired(exec.Command("cmd", "/c", "exit 1").Run()) || restartRequired(nil) || restartRequired(errors.New("x")) {
		t.Error("only exit code 3010 means restart required")
	}
}
