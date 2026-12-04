package install

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	rustupInitURL = "https://static.rust-lang.org/rustup/dist/x86_64-pc-windows-msvc/rustup-init.exe"
	buildToolsURL = "https://aka.ms/vs/17/release/vs_BuildTools.exe"

	// minRust is the oldest Rust laman accepts for Laravel Rust.
	minRust = "1.99"
)

var rustcVersionOut = regexp.MustCompile(`rustc ([0-9]+\.[0-9]+\.[0-9]+)`)

// rustupArgs are the arguments for rustup-init: unattended, the stable
// toolchain, the minimal profile. rustup keeps its default homes and makes
// its own PATH change.
func rustupArgs() []string {
	return []string{"-y", "--default-toolchain", "stable", "--profile", "minimal"}
}

// buildToolsArgs are the arguments for Microsoft's Build Tools bootstrapper:
// the C++ workload with its recommended parts, a passive progress window,
// wait for the install to end, and no automatic restart.
func buildToolsArgs() []string {
	return []string{"--add", "Microsoft.VisualStudio.Workload.VCTools", "--includeRecommended", "--passive", "--wait", "--norestart"}
}

// parseRustcVersion extracts "1.100.1" from `rustc --version` output, or "".
// A pre-release suffix ("1.99.0-beta.3") is dropped.
func parseRustcVersion(out string) string {
	if m := rustcVersionOut.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

// vswherePaths returns the installation paths vswhere printed, one per line.
func vswherePaths(out string) []string {
	var paths []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			paths = append(paths, l)
		}
	}
	return paths
}

// CargoBin is rustup's bin folder (%CARGO_HOME%\bin, else
// %USERPROFILE%\.cargo\bin), or "" when rustc.exe is not in it.
func CargoBin() string {
	home := os.Getenv("CARGO_HOME")
	if home == "" {
		u := os.Getenv("USERPROFILE")
		if u == "" {
			return ""
		}
		home = filepath.Join(u, ".cargo")
	}
	d := filepath.Join(home, "bin")
	if !exists(filepath.Join(d, "rustc.exe")) {
		return ""
	}
	return d
}

// RustVersion returns the version of rustc, looking in CargoBin first and
// then on PATH, or "".
func RustVersion() string {
	exe := ""
	if bin := CargoBin(); bin != "" {
		exe = filepath.Join(bin, "rustc.exe")
	} else if p, err := exec.LookPath("rustc"); err == nil {
		exe = p
	} else {
		return ""
	}
	out, err := exec.Command(exe, "--version").Output()
	if err != nil {
		return ""
	}
	return parseRustcVersion(string(out))
}

// Rust installs Rust with rustup when it is missing or older than 1.99, then
// brings an old toolchain up with `rustup update stable`. rustup-init is
// checked against the SHA-256 Rust publishes next to it. laman never
// uninstalls Rust.
func Rust() (string, error) {
	if v := RustVersion(); v != "" && VersionAtLeast(v, minRust) {
		fmt.Printf("Rust %s is already installed\n", v)
		return v, nil
	}
	sumText, err := getText(rustupInitURL + ".sha256")
	if err != nil {
		return "", fmt.Errorf("Rust: %w", err)
	}
	sum := strings.Fields(sumText + " ")[0]
	if !shaHex.MatchString(sum) {
		return "", fmt.Errorf("Rust: static.rust-lang.org lists no SHA-256 for rustup-init")
	}
	fmt.Println("Installing Rust with rustup")
	exe, err := fetchAs(rustupInitURL, "rustup-init.exe", sum)
	if err != nil {
		return "", err
	}
	if err := runStreaming(exe, rustupArgs()...); err != nil {
		return "", fmt.Errorf("rustup-init: %w", err)
	}
	v := RustVersion()
	if v == "" {
		return "", fmt.Errorf("Rust: rustup-init finished but rustc.exe was not found")
	}
	if !VersionAtLeast(v, minRust) {
		rustup := filepath.Join(CargoBin(), "rustup.exe")
		if err := runStreaming(rustup, "update", "stable"); err != nil {
			return "", fmt.Errorf("rustup update stable: %w", err)
		}
		if v = RustVersion(); v == "" {
			return "", fmt.Errorf("Rust: could not read the Rust version after updating")
		} else if !VersionAtLeast(v, minRust) {
			return "", fmt.Errorf("Rust %s is older than %s after `rustup update stable`", v, minRust)
		}
	}
	return v, nil
}
