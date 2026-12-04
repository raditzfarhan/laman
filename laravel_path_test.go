package main

import "testing"

func TestLaravelPath(t *testing.T) {
	got := laravelPath(`C:\a;C:\Users\x\AppData\Roaming\Composer\vendor\bin\;;C:\b`,
		[]string{`C:\node`, `C:\go\bin`}, `C:\Users\x\AppData\Roaming`)
	want := `C:\node;C:\go\bin;C:\a;C:\b`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
