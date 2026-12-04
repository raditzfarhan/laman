package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const laravelCLIDL = "https://github.com/laravel/cli-releases/releases/download/v0.4.0/"

func laravelCLIRelease(urlBase string) ghRelease {
	r := ghRelease{Tag: "v0.4.0"}
	for _, n := range []string{
		"dist-manifest.json",
		"laravel-cli-aarch64-apple-darwin.tar.xz",
		"laravel-cli-installer.ps1",
		"laravel-cli-x86_64-pc-windows-msvc.zip",
		"laravel-cli-x86_64-pc-windows-msvc.zip.sha256",
		"sha256.sum",
	} {
		r.Assets = append(r.Assets, struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		}{Name: n, URL: urlBase + n})
	}
	return r
}

func TestPickLaravelCLIAsset(t *testing.T) {
	url, sha, err := pickLaravelCLIAsset(laravelCLIRelease(laravelCLIDL))
	if err != nil {
		t.Fatal(err)
	}
	if url != laravelCLIDL+"laravel-cli-x86_64-pc-windows-msvc.zip" {
		t.Errorf("url = %q", url)
	}
	if sha != url+".sha256" {
		t.Errorf("sha url = %q", sha)
	}

	none := ghRelease{Tag: "v0.4.0", Assets: laravelCLIRelease(laravelCLIDL).Assets[:3]}
	if _, _, err := pickLaravelCLIAsset(none); err == nil {
		t.Error("a release without the Windows zip should be an error")
	}

	if _, _, err := pickLaravelCLIAsset(laravelCLIRelease("https://evil.example/download/")); err == nil ||
		!strings.Contains(err.Error(), "unexpected download URL") {
		t.Errorf("foreign URL: err = %v", err)
	}
}

func TestFindLaravelExe(t *testing.T) {
	touch := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	top := t.TempDir()
	touch(filepath.Join(top, "laravel.exe"))
	if got := findLaravelExe(top); got != filepath.Join(top, "laravel.exe") {
		t.Errorf("top-level: %q", got)
	}

	sub := t.TempDir()
	touch(filepath.Join(sub, "laravel-cli-x86_64-pc-windows-msvc", "laravel.exe"))
	if got := findLaravelExe(sub); got != filepath.Join(sub, "laravel-cli-x86_64-pc-windows-msvc", "laravel.exe") {
		t.Errorf("subfolder: %q", got)
	}

	empty := t.TempDir()
	touch(filepath.Join(empty, "readme.txt"))
	if got := findLaravelExe(empty); got != "" {
		t.Errorf("empty: %q", got)
	}
	if got := findLaravelExe(filepath.Join(empty, "missing")); got != "" {
		t.Errorf("missing dir: %q", got)
	}
}
