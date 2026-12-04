package daemon

import (
	"slices"
	"testing"

	"laman/internal/config"
)

func TestNewArgs(t *testing.T) {
	cfg := &config.Config{SitesDir: `C:\Sites`, MoreSitesDirs: []string{`D:\work`}}
	got, ok := newArgs(cfg, newReq{Name: "shop", Starter: "laravel", DB: "postgres", PHP: "8.4", Folder: `d:\WORK\`})
	want := []string{"new", "shop", "laravel", "--db", "postgres", "--php", "8.4", "--in", `d:\WORK\`}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("newArgs = %q, %v", got, ok)
	}
	if got, ok := newArgs(cfg, newReq{Name: "acme-api", Starter: "php"}); !ok || !slices.Equal(got, []string{"new", "acme-api", "php"}) {
		t.Errorf("newArgs minimal = %q, %v", got, ok)
	}
	bad := []newReq{
		{Name: "Shop", Starter: "laravel"},
		{Name: "shop", Starter: "rails"},
		{Name: "shop", Starter: "laravel-react"},
		{Name: "shop", Starter: "laravel", DB: "oracle"},
		{Name: "shop", Starter: "laravel", PHP: "8.4; rm"},
		{Name: "shop", Starter: "laravel", Folder: `C:\Windows`},
		{Name: "--help", Starter: "laravel"},
		{Name: "a--b", Starter: "laravel"},
	}
	for _, b := range bad {
		if args, ok := newArgs(cfg, b); ok {
			t.Errorf("newArgs(%+v) accepted: %q", b, args)
		}
	}
}

func TestNewArgsGoRust(t *testing.T) {
	cfg := &config.Config{}
	for _, st := range []string{"laravel-go", "laravel-rust"} {
		got, ok := newArgs(cfg, newReq{Name: "shop", Starter: st})
		if !ok || !slices.Equal(got, []string{"new", "shop", st}) {
			t.Errorf("newArgs(%s) = %q, %v", st, got, ok)
		}
		// Even if the form sent them, a Go or Rust starter takes neither.
		got, ok = newArgs(cfg, newReq{Name: "shop", Starter: st, DB: "mariadb", PHP: "8.4"})
		if !ok || slices.Contains(got, "--php") || slices.Contains(got, "--db") {
			t.Errorf("newArgs(%s, db, php) = %q, %v", st, got, ok)
		}
	}
}

func TestNewArgsLaravelChoices(t *testing.T) {
	cfg := &config.Config{}
	got, ok := newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Kit: "livewire", Auth: "workos",
		Teams: true, LivewireClass: true, Tests: "phpunit", Boost: "no", DB: "postgres"})
	want := []string{"new", "shop", "laravel", "--db", "postgres", "--kit", "livewire", "--auth", "workos",
		"--teams", "--livewire-class-components", "--tests", "phpunit", "--no-boost"}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("newArgs = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Boost: "yes"})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel", "--boost"}) {
		t.Errorf("boost yes = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Using: "acme/kit"})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel", "--using", "acme/kit"}) {
		t.Errorf("using = %q, %v", got, ok)
	}
	// Choices laman new refuses without the right kit are dropped.
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Auth: "laravel", Teams: true})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel"}) {
		t.Errorf("auth and teams without a kit = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Using: "acme/kit", Auth: "workos", Teams: true})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel", "--using", "acme/kit"}) {
		t.Errorf("auth and teams with --using = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Kit: "vue", LivewireClass: true})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel", "--kit", "vue"}) {
		t.Errorf("vue with livewire class components = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "laravel", Kit: "react", Auth: "none", Teams: true})
	if !ok || !slices.Equal(got, []string{"new", "shop", "laravel", "--kit", "react", "--auth", "none"}) {
		t.Errorf("teams with auth none = %q, %v", got, ok)
	}
	bad := []newReq{
		{Name: "shop", Starter: "laravel", Kit: "angular"},
		{Name: "shop", Starter: "laravel", Using: "x; rm"},
		{Name: "shop", Starter: "laravel", Using: "-x/y"},
		{Name: "shop", Starter: "laravel", Boost: "maybe"},
		{Name: "shop", Starter: "laravel", Auth: "github"},
		{Name: "shop", Starter: "laravel", Tests: "codeception"},
		{Name: "shop", Starter: "laravel", Kit: "react", Using: "acme/kit"},
	}
	for _, b := range bad {
		if args, ok := newArgs(cfg, b); ok {
			t.Errorf("newArgs(%+v) accepted: %q", b, args)
		}
	}
	// Stale Laravel choices from the form are ignored for other starters.
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "php", Kit: "react"})
	if !ok || slices.Contains(got, "--kit") {
		t.Errorf("php with kit = %q, %v", got, ok)
	}
	got, ok = newArgs(cfg, newReq{Name: "shop", Starter: "php", Kit: "angular"})
	if !ok || slices.Contains(got, "--kit") {
		t.Errorf("php with invalid kit = %q, %v", got, ok)
	}
}
