package install

import (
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
