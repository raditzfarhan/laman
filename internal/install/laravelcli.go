package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"laman/internal/config"
)

const (
	laravelCLIAPI      = "https://api.github.com/repos/laravel/cli-releases/releases/latest"
	laravelCLIDownload = "https://github.com/laravel/cli-releases/releases/download/"
	laravelCLIAsset    = "laravel-cli-x86_64-pc-windows-msvc.zip"
)

// pickLaravelCLIAsset returns the Windows x64 zip of a laravel/cli-releases
// release and the URL of its .sha256 file.
func pickLaravelCLIAsset(rel ghRelease) (url, shaURL string, err error) {
	for _, a := range rel.Assets {
		switch a.Name {
		case laravelCLIAsset:
			url = a.URL
		case laravelCLIAsset + ".sha256":
			shaURL = a.URL
		}
	}
	if url == "" || shaURL == "" {
		return "", "", fmt.Errorf("Laravel CLI %s: no Windows x64 build published", rel.Tag)
	}
	for _, u := range []string{url, shaURL} {
		if !strings.HasPrefix(u, laravelCLIDownload) {
			return "", "", fmt.Errorf("Laravel CLI: unexpected download URL %q", u)
		}
	}
	return url, shaURL, nil
}

// findLaravelExe locates laravel.exe directly in dir or one folder below it,
// or returns "".
func findLaravelExe(dir string) string {
	p := filepath.Join(dir, "laravel.exe")
	if exists(p) {
		return p
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if p := filepath.Join(dir, e.Name(), "laravel.exe"); exists(p) {
			return p
		}
	}
	return ""
}

// LaravelCLI installs the newest Laravel CLI (laravel/cli-releases), verified
// against the release's .sha256 file, unless it is already present. `laman
// laravel` runs it.
func LaravelCLI() (string, error) {
	var rel ghRelease
	if err := getJSON(laravelCLIAPI, &rel); err != nil {
		return "", fmt.Errorf("Laravel CLI: %w", err)
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	if !versionTag.MatchString(version) {
		return "", fmt.Errorf("Laravel CLI: unexpected release tag %q", rel.Tag)
	}
	url, shaURL, err := pickLaravelCLIAsset(rel)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(config.BinDir("laravel"), version)
	if findLaravelExe(dest) != "" {
		fmt.Printf("Laravel CLI %s is already installed\n", version)
		return version, nil
	}
	text, err := getText(shaURL)
	if err != nil {
		return "", fmt.Errorf("Laravel CLI %s: %w", version, err)
	}
	var sum string
	if f := strings.Fields(text); len(f) > 0 {
		sum = f[0]
	}
	if !shaHex.MatchString(sum) {
		return "", fmt.Errorf("Laravel CLI %s: the .sha256 file holds no SHA-256", version)
	}
	fmt.Printf("Installing Laravel CLI %s\n", version)
	zip, err := fetch(url, sum)
	if err != nil {
		return "", err
	}
	if err := unpack(zip, dest); err != nil {
		return "", err
	}
	if findLaravelExe(dest) == "" {
		return "", fmt.Errorf("Laravel CLI %s: the zip has no laravel.exe", version)
	}
	return version, nil
}

// LaravelCLIExe is the newest installed laravel.exe, or "".
func LaravelCLIExe() string {
	v := config.Latest("laravel")
	if v == "" {
		return ""
	}
	return findLaravelExe(filepath.Join(config.BinDir("laravel"), v))
}
