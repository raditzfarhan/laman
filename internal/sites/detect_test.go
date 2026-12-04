package sites

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	at := func(p string) string { return filepath.Join(dir, p) }
	// Laravel: composer.json wins over its Vite package.json.
	write(t, at(`laravel\composer.json`), `{}`)
	write(t, at(`laravel\package.json`), `{"scripts":{"dev":"vite"},"devDependencies":{"vite":"6"}}`)
	write(t, at(`laravel\public\index.php`), `<?php`)
	write(t, at(`shop\package.json`), `{"scripts":{"dev":"nuxt dev"},"dependencies":{"nuxt":"3"}}`)
	write(t, at(`shop\pnpm-lock.yaml`), ``)
	write(t, at(`console\package.json`), `{"scripts":{"lint":"eslint"},"devDependencies":{"@quasar/app-webpack":"3"}}`)
	write(t, at(`api\package.json`), `{"dependencies":{"express":"4"}}`)
	write(t, at(`api\server.js`), ``)
	write(t, at(`landing\index.html`), `<h1>hi`)
	write(t, at(`group\web\package.json`), `{}`)
	write(t, at(`group\api\composer.json`), `{}`)
	write(t, at(`infra\main.tf`), ``)
	write(t, at(`lib\package.json`), `{"scripts":{"test":"vitest"}}`)

	want := map[string][3]string{
		"laravel": {KindPHP, "", ""},
		"shop":    {KindNode, "Nuxt", "pnpm run dev"},
		"console": {KindNode, "Quasar", `node_modules\.bin\quasar dev`},
		"api":     {KindNode, "Express", "node server.js"},
		"landing": {KindStatic, "", ""},
		"group":   {KindGroup, "", ""},
		"infra":   {KindNone, "", ""},
		"lib":     {KindNone, "", ""},
	}
	for _, s := range Discover([]Folder{{Dir: dir}}, "test", nil) {
		w, ok := want[s.Name]
		if !ok {
			continue
		}
		if got := [3]string{s.Kind, s.Framework, s.DevCmd}; got != w {
			t.Errorf("%s: got %q want %q", s.Name, got, w)
		}
	}
	if got := SubProjects(at("group")); len(got) != 2 {
		t.Errorf("SubProjects: %v", got)
	}
}

func TestPackageManager(t *testing.T) {
	dir := t.TempDir()
	at := func(p string) string { return filepath.Join(dir, p) }
	old := time.Now().Add(-time.Hour)

	write(t, at(`plain\package.json`), `{}`)
	// packageManager field wins over lock files.
	write(t, at(`field\package.json`), `{"packageManager":"pnpm@9.1.0"}`)
	write(t, at(`field\package-lock.json`), `{}`)
	// A stale bun lock next to node_modules that npm filled.
	write(t, at(`mixed\package.json`), `{}`)
	write(t, at(`mixed\bun.lockb`), ``)
	write(t, at(`mixed\package-lock.json`), `{}`)
	write(t, at(`mixed\node_modules\.package-lock.json`), `{}`)
	// Not installed yet: the newest lock file.
	write(t, at(`locks\package.json`), `{}`)
	write(t, at(`locks\package-lock.json`), `{}`)
	write(t, at(`locks\yarn.lock`), ``)
	os.Chtimes(at(`locks\package-lock.json`), old, old)
	write(t, at(`pnpmmods\package.json`), `{}`)
	write(t, at(`pnpmmods\node_modules\.modules.yaml`), ``)
	write(t, at(`bun\package.json`), `{}`)
	write(t, at(`bun\bun.lock`), ``)

	want := map[string]string{"plain": "npm", "field": "pnpm", "mixed": "npm", "locks": "yarn", "pnpmmods": "pnpm", "bun": "bun"}
	for name, exp := range want {
		if got := PackageManager(at(name)); got != exp {
			t.Errorf("PackageManager(%s) = %s, want %s", name, got, exp)
		}
	}
}

func detectDir(dir string) Site {
	s := Site{Path: dir, Root: dir}
	detect(&s)
	return s
}

const devPkg = `{"scripts":{"dev":"concurrently a b"}}`

func TestDetectLaravelGo(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module app\n\ngo 1.27\n\nrequire go.laravel.com v0.1.1\n")
	write(t, filepath.Join(dir, "package.json"), devPkg)
	s := detectDir(dir)
	if s.Kind != KindGo || s.Framework != "Laravel Go" || s.DevCmd != "npm run dev" {
		t.Errorf("got %q %q %q", s.Kind, s.Framework, s.DevCmd)
	}
	if v, ok := LaravelGo(dir); !ok || v != "v0.1.1" {
		t.Errorf("LaravelGo = %q, %v", v, ok)
	}
}

func TestDetectLaravelGoRequireBlock(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module app\n\nrequire (\n\tgo.laravel.com v0.2.0\n\tgithub.com/x/y v1.0.0 // indirect\n)\n")
	s := detectDir(dir)
	if s.Kind != KindGo {
		t.Errorf("kind = %q", s.Kind)
	}
	if v, ok := LaravelGo(dir); !ok || v != "v0.2.0" {
		t.Errorf("LaravelGo = %q, %v", v, ok)
	}
}

func TestDetectLaravelRust(t *testing.T) {
	for name, toml := range map[string]string{
		"inline":    "[package]\nname = \"app\"\n\n[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\"database-postgres\"] }\n\n[profile.dev]\nopt-level = 1\n",
		"plain":     "[dependencies]\nlaravel-rust = \"0.1\"\n",
		"commented": "[dependencies] # the crates\nlaravel-rust = \"0.1\"\n",
		"table":     "[dependencies.laravel-rust]\nversion = \"0.1\"\nfeatures = [\"redis\"]\n",
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "Cargo.toml"), toml)
		s := detectDir(dir)
		if s.Kind != KindRust || s.Framework != "Laravel Rust" {
			t.Errorf("%s: got %q %q", name, s.Kind, s.Framework)
		}
		if v, ok := LaravelRust(dir); !ok || v != "0.1" {
			t.Errorf("%s: requirement = %q, %v", name, v, ok)
		}
		write(t, filepath.Join(dir, "Cargo.lock"), "[[package]]\nname = \"other\"\nversion = \"9.9.9\"\n\n[[package]]\nname = \"laravel-rust\"\nversion = \"0.1.5\"\n")
		if v, ok := LaravelRust(dir); !ok || v != "0.1.5" {
			t.Errorf("%s: locked = %q, %v", name, v, ok)
		}
	}
}

func TestDetectGoWithoutPackageJSON(t *testing.T) {
	g := t.TempDir()
	write(t, filepath.Join(g, "go.mod"), "module app\n\nrequire go.laravel.com v0.1.1\n")
	if s := detectDir(g); s.Kind != KindGo || s.DevCmd != "go run github.com/air-verse/air@v1.67.4" {
		t.Errorf("go: %q %q", s.Kind, s.DevCmd)
	}
	r := t.TempDir()
	write(t, filepath.Join(r, "Cargo.toml"), "[dependencies]\nlaravel-rust = \"0.1\"\n")
	if s := detectDir(r); s.Kind != KindRust || s.DevCmd != "cargo run" {
		t.Errorf("rust: %q %q", s.Kind, s.DevCmd)
	}
}

func TestDetectPHPWinsOverGoMod(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "composer.json"), `{}`)
	write(t, filepath.Join(dir, "go.mod"), "module app\n\nrequire go.laravel.com v0.1.1\n")
	if s := detectDir(dir); s.Kind != KindPHP {
		t.Errorf("kind = %q", s.Kind)
	}
}

func TestDetectPlainGoIsNotLaravel(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module app\n\ngo 1.27\n")
	write(t, filepath.Join(dir, "package.json"), devPkg)
	if s := detectDir(dir); s.Kind != KindNode {
		t.Errorf("kind = %q", s.Kind)
	}
}

func TestDetectRustDevDependencyOnly(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Cargo.toml"), "[dev-dependencies]\nlaravel-rust = \"0.1\"\n")
	if s := detectDir(dir); s.Kind == KindRust {
		t.Errorf("kind = %q", s.Kind)
	}
}

func TestDevServerKind(t *testing.T) {
	for k, want := range map[string]bool{
		KindNode: true, KindGo: true, KindRust: true,
		KindPHP: false, KindStatic: false, KindProxy: false, KindGroup: false, KindNone: false, "": false,
	} {
		if got := DevServerKind(k); got != want {
			t.Errorf("DevServerKind(%q) = %v", k, got)
		}
	}
}
