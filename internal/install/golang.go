package install

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"laman/internal/config"
)

const goDL = "https://go.dev/dl/"

type goFile struct {
	Filename string `json:"filename"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	SHA256   string `json:"sha256"`
	Kind     string `json:"kind"`
}

type goRelease struct {
	Version string   `json:"version"`
	Stable  bool     `json:"stable"`
	Files   []goFile `json:"files"`
}

var goVersionOut = regexp.MustCompile(`go version go([0-9]+(?:\.[0-9]+)+)`)

// Go installs a Go toolchain from go.dev: the newest stable release when want
// is empty, the newest of a line for "1.26", or an exact "1.26.9". The zip is
// checked against the SHA-256 go.dev lists for it.
func Go(want string) (string, error) {
	var rels []goRelease
	if err := getJSON(goDL+"?mode=json&include=all", &rels); err != nil {
		return "", fmt.Errorf("Go: %w", err)
	}
	rel, file, err := pickGo(rels, want)
	if err != nil {
		return "", err
	}
	version := strings.TrimPrefix(rel.Version, "go")
	if !shaHex.MatchString(file.SHA256) {
		return "", fmt.Errorf("Go %s: go.dev lists no SHA-256 for the download", version)
	}
	dest := filepath.Join(config.BinDir("go"), version)
	goExe := filepath.Join(dest, "bin", "go.exe")
	if exists(goExe) {
		fmt.Printf("Go %s is already installed\n", version)
		return version, nil
	}
	fmt.Printf("Installing Go %s\n", version)
	zip, err := fetch(goDL+file.Filename, file.SHA256)
	if err != nil {
		return "", err
	}
	if err := unpack(zip, dest); err != nil {
		return "", err
	}
	if !exists(goExe) {
		return "", fmt.Errorf("Go %s: the zip has no bin/go.exe", version)
	}
	return version, nil
}

// pickGo chooses the stable release for want (newest first in the list) and
// its windows/amd64 zip.
func pickGo(rels []goRelease, want string) (goRelease, goFile, error) {
	want = strings.TrimPrefix(strings.TrimSpace(want), "go")
	for _, r := range rels {
		v := strings.TrimPrefix(r.Version, "go")
		if !r.Stable || !versionTag.MatchString(v) {
			continue
		}
		if want != "" && v != want && !strings.HasPrefix(v, want+".") {
			continue
		}
		for _, f := range r.Files {
			if f.OS == "windows" && f.Arch == "amd64" && f.Kind == "archive" && strings.HasSuffix(f.Filename, ".zip") {
				if strings.ContainsAny(f.Filename, `/\:`) || strings.Contains(f.Filename, "..") {
					return goRelease{}, goFile{}, fmt.Errorf("Go %s: unsafe file name %q", v, f.Filename)
				}
				return r, f, nil
			}
		}
		return goRelease{}, goFile{}, fmt.Errorf("Go %s has no windows-amd64 zip on go.dev", v)
	}
	if want == "" {
		return goRelease{}, goFile{}, fmt.Errorf("go.dev lists no stable Go release")
	}
	return goRelease{}, goFile{}, fmt.Errorf("no Go %s release on go.dev", want)
}

// GoBin is the bin folder of the newest Go laman installed, or "".
func GoBin() string {
	v := config.Latest("go")
	if v == "" {
		return ""
	}
	d := filepath.Join(config.BinDir("go"), v, "bin")
	if !exists(filepath.Join(d, "go.exe")) {
		return ""
	}
	return d
}

// parseGoVersion extracts "1.27.3" from `go version` output, or "".
func parseGoVersion(out string) string {
	if m := goVersionOut.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

// GoVersion runs goExe and returns its version, or "".
func GoVersion(goExe string) string {
	out, err := exec.Command(goExe, "version").Output()
	if err != nil {
		return ""
	}
	return parseGoVersion(string(out))
}

// FindGo returns laman's Go if installed, else go.exe from PATH, with its
// version. Both are "" when there is none.
func FindGo() (exe, version string) {
	if bin := GoBin(); bin != "" {
		exe = filepath.Join(bin, "go.exe")
	} else if p, err := exec.LookPath("go"); err == nil {
		exe = p
	} else {
		return "", ""
	}
	return exe, GoVersion(exe)
}

// VersionAtLeast reports whether have is the same as or newer than need,
// comparing dotted versions numerically ("1.27.3" >= "1.27").
func VersionAtLeast(have, need string) bool {
	return config.CompareVersions(have, need) >= 0
}
