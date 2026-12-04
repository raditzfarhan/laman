package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"laman/internal/sites"
)

func TestWorkerArgs(t *testing.T) {
	ok := []struct {
		kind         string
		args         []string
		action, site string
	}{
		{"reverb", []string{"env"}, "env", ""},
		{"reverb", []string{"on", "acme"}, "on", "acme"},
		{"queue", []string{"status"}, "status", ""},
		{"queue", []string{"log", "acme"}, "log", "acme"},
		{"queue", nil, "status", ""},
		{"queue", []string{}, "status", ""},
	}
	for _, c := range ok {
		a, s, err := parseWorkerArgs(c.kind, c.args)
		if err != nil || a != c.action || s != c.site {
			t.Errorf("parseWorkerArgs(%s, %v) = %q, %q, %v; want %q, %q", c.kind, c.args, a, s, err, c.action, c.site)
		}
	}
	bad := []struct {
		kind string
		args []string
	}{
		{"reverb", []string{"bogus"}},
		{"reverb", []string{"on", "acme", "x"}},
		{"queue", []string{"env"}},
	}
	for _, c := range bad {
		_, _, err := parseWorkerArgs(c.kind, c.args)
		if err == nil || err.Error() != workerUsage {
			t.Errorf("parseWorkerArgs(%s, %v) err = %v, want the usage text", c.kind, c.args, err)
		}
	}
}

func TestCheckWorkerSite(t *testing.T) {
	dir := t.TempDir() // no artisan file
	goSite := sites.Site{Host: "g.test", Path: dir, Kind: sites.KindGo}
	rustSite := sites.Site{Host: "r.test", Path: dir, Kind: sites.KindRust}
	for _, s := range []sites.Site{goSite, rustSite} {
		if err := checkWorkerSite("reverb", s); err != nil {
			t.Errorf("reverb for %s: %v", s.Kind, err)
		}
		if err := checkWorkerSite("queue", s); err == nil {
			t.Errorf("queue for %s without artisan should fail", s.Kind)
		}
	}
	php := sites.Site{Host: "p.test", Path: dir, Kind: sites.KindPHP}
	if err := checkWorkerSite("reverb", php); err == nil {
		t.Error("reverb for a PHP site without artisan should fail")
	}
	if err := os.WriteFile(filepath.Join(dir, "artisan"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkerSite("queue", php); err != nil {
		t.Errorf("queue with artisan: %v", err)
	}
}

func TestRustNeedsReverbFeature(t *testing.T) {
	rust := sites.Site{Host: "r.test", Kind: sites.KindRust}
	msg := rustNeedsReverbFeature(rust, reverbFact{})
	if !strings.Contains(msg, `features = ["reverb"]`) || !strings.Contains(msg, "Cargo.toml") {
		t.Errorf("message = %q", msg)
	}
	if got := rustNeedsReverbFeature(rust, reverbFact{Installed: true}); got != "" {
		t.Errorf("with the feature: %q", got)
	}
	if got := rustNeedsReverbFeature(sites.Site{Kind: sites.KindGo}, reverbFact{}); got != "" {
		t.Errorf("go site: %q", got)
	}
}
