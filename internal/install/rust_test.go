package install

import (
	"reflect"
	"testing"
)

func TestParseRustcVersion(t *testing.T) {
	for in, want := range map[string]string{
		"rustc 1.100.1 (abc 2026-11-20)\n":  "1.100.1",
		"rustc 1.99.0-beta.3 (abc 2026-11)": "1.99.0",
		"":                                  "",
	} {
		if got := parseRustcVersion(in); got != want {
			t.Errorf("parseRustcVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVswherePaths(t *testing.T) {
	got := vswherePaths(`C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools` + "\r\n")
	want := []string{`C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("vswherePaths = %q, want %q", got, want)
	}
	if got := vswherePaths(""); len(got) != 0 {
		t.Errorf("vswherePaths(\"\") = %q, want none", got)
	}
}

// rustup's -y mode is non-interactive and does not stop at the Visual Studio
// prerequisite prompt, so no extra flag is passed. The manual run at the end
// of the plan confirms this.
func TestRustupArgs(t *testing.T) {
	want := []string{"-y", "--default-toolchain", "stable", "--profile", "minimal"}
	if got := rustupArgs(); !reflect.DeepEqual(got, want) {
		t.Errorf("rustupArgs = %q, want %q", got, want)
	}
}

func TestBuildToolsArgs(t *testing.T) {
	want := []string{"--add", "Microsoft.VisualStudio.Workload.VCTools", "--includeRecommended", "--passive", "--wait", "--norestart"}
	if got := buildToolsArgs(); !reflect.DeepEqual(got, want) {
		t.Errorf("buildToolsArgs = %q, want %q", got, want)
	}
}
