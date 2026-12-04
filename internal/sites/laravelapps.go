package sites

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// DevServerKind reports whether sites of this kind run their own dev server
// process (a DevCmd) rather than being served by laman directly.
func DevServerKind(kind string) bool {
	return kind == KindNode || kind == KindGo || kind == KindRust
}

// laravelAppCmd is the dev command for a Laravel Go or Rust app: the
// package.json "dev" script when there is one, else the fallback.
func laravelAppCmd(dir, fallback string) string {
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg pkgJSON
		if json.Unmarshal(b, &pkg) == nil && strings.TrimSpace(pkg.Scripts["dev"]) != "" {
			return PackageManager(dir) + " run dev"
		}
	}
	return fallback
}

// LaravelGo reports whether dir is a Laravel Go app, which requires
// go.laravel.com in go.mod, and the version it requires ("v0.1.1").
func LaravelGo(dir string) (version string, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", false
	}
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		line, _, _ = strings.Cut(line, "//")
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case inBlock && f[0] == ")":
			inBlock = false
		case inBlock && f[0] == "go.laravel.com" && len(f) >= 2:
			return f[1], true
		case !inBlock && f[0] == "require" && len(f) >= 2 && f[1] == "(":
			inBlock = true
		case !inBlock && f[0] == "require" && len(f) >= 3 && f[1] == "go.laravel.com":
			return f[2], true
		}
	}
	return "", false
}

// LaravelRust reports whether dir is a Laravel Rust app, which depends on
// laravel-rust in Cargo.toml, and its version: the one Cargo.lock locked,
// else the requirement in Cargo.toml.
func LaravelRust(dir string) (version string, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return "", false
	}
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			if i := strings.Index(line, "]"); i >= 0 { // drop a trailing comment
				line = line[:i+1]
			}
			section = strings.TrimSpace(strings.Trim(line, "[] \t"))
			if section == "dependencies.laravel-rust" {
				ok = true
			}
			continue
		}
		key, val, found := strings.Cut(line, "=")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !found {
			continue
		}
		switch {
		case section == "dependencies" && key == "laravel-rust":
			ok = true
			if v := quoted(val); strings.HasPrefix(val, `"`) {
				version = v
			} else if i := strings.Index(val, "version"); i >= 0 {
				_, rest, _ := strings.Cut(val[i:], "=")
				version = quoted(strings.TrimSpace(rest))
			}
		case section == "dependencies.laravel-rust" && key == "version":
			version = quoted(val)
		}
	}
	if !ok {
		return "", false
	}
	if v := lockedVersion(filepath.Join(dir, "Cargo.lock"), "laravel-rust"); v != "" {
		version = v
	}
	return version, true
}

// lockedVersion reads the version of a package from a Cargo.lock.
func lockedVersion(lock, pkg string) string {
	b, err := os.ReadFile(lock)
	if err != nil {
		return ""
	}
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "[[package]]":
			in = false
		case strings.HasPrefix(line, "name"):
			_, v, _ := strings.Cut(line, "=")
			in = quoted(strings.TrimSpace(v)) == pkg
		case in && strings.HasPrefix(line, "version"):
			_, v, _ := strings.Cut(line, "=")
			return quoted(strings.TrimSpace(v))
		}
	}
	return ""
}

// quoted returns the text of the first "..." in s, or "".
func quoted(s string) string {
	_, rest, ok := strings.Cut(s, `"`)
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(rest, `"`)
	return v
}
