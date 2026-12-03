package desktop

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// runningCopy copies a system exe to dir/name and starts it, so the file
// stays locked the way a `laman share` or `laman npm run dev` in another
// terminal keeps laman.exe locked.
func runningCopy(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Skip("no PING.EXE:", err)
	}
	exe := filepath.Join(dir, name)
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	time.Sleep(200 * time.Millisecond)
	return exe
}

func TestReplaceExeWhileRunning(t *testing.T) {
	dir := t.TempDir()
	dest := runningCopy(t, dir, "laman.exe")
	tmp := dest + ".new"
	fresh := []byte("MZ fresh build")
	if err := os.WriteFile(tmp, fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceExe(tmp, dest); err != nil {
		t.Fatalf("ReplaceExe: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, fresh) {
		t.Fatalf("dest = %q, %v; want the fresh build", got, err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("%s left behind", tmp)
	}
}

// A copy moved aside earlier can itself still be running; the next
// replacement must not trip over it.
func TestReplaceExeWhenOldIsRunningToo(t *testing.T) {
	dir := t.TempDir()
	runningCopy(t, dir, "laman.exe.old")
	dest := runningCopy(t, dir, "laman.exe")
	tmp := dest + ".new"
	if err := os.WriteFile(tmp, []byte("MZ fresh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceExe(tmp, dest); err != nil {
		t.Fatalf("ReplaceExe: %v", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "MZ fresh" {
		t.Fatalf("dest = %q", got)
	}
}

func TestReplaceExeNoDest(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "laman.exe")
	tmp := dest + ".new"
	os.WriteFile(tmp, []byte("MZ"), 0o755)
	if err := ReplaceExe(tmp, dest); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveOldExes(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "laman.exe")
	for _, n := range []string{"laman.exe.old", "laman.exe.old2", "lamanw.exe.old"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	os.WriteFile(dest, nil, 0o644)
	RemoveOldExes(dest)
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 2 { // laman.exe and lamanw.exe.old (another exe's leftovers)
		t.Fatalf("left %v", left)
	}
}
