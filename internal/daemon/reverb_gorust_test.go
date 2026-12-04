package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"laman/internal/config"
	"laman/internal/sites"
)

func TestReverbCommandGo(t *testing.T) {
	site := sites.Site{Name: "shop", Host: "shop.test", Path: t.TempDir(), Kind: sites.KindGo}
	exe, args, env := reverbCommand(site, 8091)
	if b := strings.ToLower(filepath.Base(exe)); b != "go.exe" && b != "go" {
		t.Errorf("exe = %q", exe)
	}
	if !slices.Equal(args, []string{"run", ".", "reverb:start"}) {
		t.Errorf("args = %v", args)
	}
	if !slices.Contains(env, "REVERB_SERVER_PORT=8091") || !slices.Contains(env, "REVERB_SERVER_HOST=127.0.0.1") {
		t.Errorf("env = %v", env)
	}
}

func TestReverbCommandRust(t *testing.T) {
	site := sites.Site{Name: "shop", Host: "shop.test", Path: t.TempDir(), Kind: sites.KindRust}
	exe, args, env := reverbCommand(site, 8092)
	if b := strings.ToLower(filepath.Base(exe)); b != "cargo.exe" && b != "cargo" {
		t.Errorf("exe = %q", exe)
	}
	if !slices.Equal(args, []string{"run", "--quiet", "--", "reverb:start"}) {
		t.Errorf("args = %v", args)
	}
	if !slices.Contains(env, "REVERB_SERVER_PORT=8092") {
		t.Errorf("env = %v", env)
	}
}

func TestReverbReadyWait(t *testing.T) {
	if got := reverbReadyWait(sites.KindRust); got != 20*time.Minute {
		t.Errorf("rust = %s", got)
	}
	if got := reverbReadyWait(sites.KindGo); got != 5*time.Minute {
		t.Errorf("go = %s", got)
	}
	if got := reverbReadyWait(sites.KindPHP); got != workerReadyWait {
		t.Errorf("php = %s", got)
	}
}

func goSiteDaemon(t *testing.T, kind string, env string) (*daemon, sites.Site) {
	t.Helper()
	t.Setenv("LAMAN_HOME", t.TempDir())
	dir := t.TempDir()
	if env != "" {
		os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o644)
	}
	s := sites.Site{Name: "shop", Host: "shop.test", Path: dir, Kind: kind}
	d := &daemon{cfg: config.Default(), sites: []sites.Site{s}}
	d.cfg.QueueWorkers, d.cfg.Reverb = map[string]bool{"shop": true}, map[string]bool{"shop": true}
	return d, s
}

func TestStartWorkerReverbGoSite(t *testing.T) {
	d, _ := goSiteDaemon(t, sites.KindGo, "")
	oldCmd := workerCommand
	t.Cleanup(func() { d.stopAllWorkers(); workerCommand = oldCmd })
	workerCommand = func(w *worker) (*exec.Cmd, string, error) {
		return shellCmd("ping -n 30 127.0.0.1 >nul"), "fake", nil
	}
	if err := d.startWorker(workerReverb, "shop.test"); err != nil {
		t.Fatalf("reverb on a Go site: %v", err)
	}
	err := d.startWorker(workerQueue, "shop.test")
	if err == nil || !strings.Contains(err.Error(), "is not a Laravel app") {
		t.Errorf("queue on a Go site: %v", err)
	}
}

func TestSetupReverbEnvFillsAppCredentials(t *testing.T) {
	d, s := goSiteDaemon(t, sites.KindGo, "APP_NAME=x\nREVERB_APP_KEY=\n")
	old := workersCaddyChanged
	t.Cleanup(func() { workersCaddyChanged = old })
	if _, err := d.setupReverbEnv(s); err != nil {
		t.Fatal(err)
	}
	vals, _ := readEnvFile(s.Path)
	if !regexp.MustCompile(`^\d{6}$`).MatchString(vals["REVERB_APP_ID"]) {
		t.Errorf("id = %q", vals["REVERB_APP_ID"])
	}
	alnum := regexp.MustCompile(`^[a-z0-9]{20}$`)
	if !alnum.MatchString(vals["REVERB_APP_KEY"]) || !alnum.MatchString(vals["REVERB_APP_SECRET"]) {
		t.Errorf("key %q secret %q", vals["REVERB_APP_KEY"], vals["REVERB_APP_SECRET"])
	}
	if vals["BROADCAST_CONNECTION"] != "reverb" || vals["VITE_REVERB_HOST"] != "shop.test" {
		t.Errorf("reverbEnv keys missing: %v", vals)
	}
	// Existing credentials are kept.
	key := vals["REVERB_APP_KEY"]
	if _, err := d.setupReverbEnv(s); err != nil {
		t.Fatal(err)
	}
	if v, _ := readEnvFile(s.Path); v["REVERB_APP_KEY"] != key {
		t.Errorf("key changed on second run")
	}

	// A PHP site keeps today's behaviour.
	d2, s2 := goSiteDaemon(t, sites.KindPHP, "REVERB_APP_KEY=\n")
	if _, err := d2.setupReverbEnv(s2); err == nil {
		t.Errorf("PHP site with empty key: want the reverb:install error")
	}
	if v, _ := readEnvFile(s2.Path); v["REVERB_APP_ID"] != "" {
		t.Errorf("PHP site credentials were filled")
	}
}

func TestSiteDetailGoWorkers(t *testing.T) {
	d, s := goSiteDaemon(t, sites.KindGo, "")
	os.WriteFile(filepath.Join(s.Path, "package.json"), []byte(`{"scripts":{"dev":"concurrently \"go run .\" \"go run . queue:work\""}}`), 0o644)
	f := d.workersFact(s, d.cfg)
	if !f.Laravel || f.Kind != sites.KindGo || f.Queue.Mode != "dev" {
		t.Errorf("fact = %+v", f)
	}
	if !f.Reverb.Installed || f.Reverb.NeedsInstall {
		t.Errorf("reverb fact = %+v", f.Reverb)
	}
}
