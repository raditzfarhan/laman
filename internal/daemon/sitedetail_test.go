package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"laman/internal/config"
	"laman/internal/sites"
)

func detailFixture(t *testing.T, list ...sites.Site) (*daemon, *http.ServeMux) {
	t.Helper()
	d := &daemon{cfg: config.Default(), sites: list}
	old := detailConfig
	detailConfig = func(d *daemon) *config.Config { return d.cfg }
	t.Cleanup(func() { detailConfig = old })
	mux := http.NewServeMux()
	d.siteDetailRoutes(mux)
	return d, mux
}

func call(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestDetailUnknownSite(t *testing.T) {
	_, mux := detailFixture(t, sites.Site{Name: "db", Host: "db.test", App: "dbzuper", Path: t.TempDir()})
	for _, host := range []string{"gone.test", "db.test"} { // missing, and an app site
		if rec := call(mux, "GET", "/api/sites/detail?site="+host, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", host, rec.Code)
		}
	}
}

func TestDetailLaravelSite(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".env", "APP_KEY=x\nDB_CONNECTION=mysql\nDB_DATABASE=acme\nCACHE_STORE=redis\n")
	writeFile(t, dir, "composer.json", "{}")
	writeFile(t, dir, "package.json", "{}")
	_, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindPHP})

	rec := call(mux, "GET", "/api/sites/detail?site=acme.test", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got siteDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Facts.DB == nil || got.Facts.DB.Kind != "mariadb" || got.Facts.DB.Name != "acme" {
		t.Errorf("facts.db = %+v", got.Facts.DB)
	}
	want := []packageFact{{Kind: "composer"}, {Kind: "node"}}
	if len(got.Packages) != 2 || got.Packages[0] != want[0] || got.Packages[1] != want[1] {
		t.Errorf("packages = %+v, want %+v", got.Packages, want)
	}
	if got.Node == nil || got.Node.PM != "npm" {
		t.Errorf("node = %+v", got.Node)
	}
	if got.Size.State != "measuring" && got.Size.State != "done" {
		t.Errorf("size.state = %q", got.Size.State)
	}
	for _, k := range []string{"mariadb", "postgres", "redis", "mailpit"} {
		if _, ok := got.Services[k]; !ok {
			t.Errorf("services has no %s", k)
		}
	}
	// JSON is lower camelCase like the rest of the API.
	for _, key := range []string{`"facts"`, `"packages"`, `"present"`, `"pm"`, `"running"`, `"http"`} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Errorf("reply has no %s key: %s", key, rec.Body)
		}
	}
}

func TestWorkersFactSuggests(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "artisan", "<?php\n")
	writeFile(t, dir, "composer.json", `{"require":{"laravel/reverb":"^1.0"}}`)
	writeFile(t, dir, ".env", "APP_KEY=x\nQUEUE_CONNECTION=redis\n")
	_, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindPHP})

	rec := call(mux, "GET", "/api/sites/detail?site=acme.test", "")
	var got siteDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Workers == nil {
		t.Fatalf("detail: %v %s", err, rec.Body)
	}
	w := got.Workers
	if !w.Laravel || !w.Queue.Suggest || w.Queue.On || w.Queue.Inline || w.Queue.Status.State != workerOff {
		t.Errorf("queue = %+v (laravel %v)", w.Queue, w.Laravel)
	}
	if !w.Reverb.Installed || !w.Reverb.Suggest || w.Reverb.On || !w.Reverb.NeedsInstall || w.Reverb.Port != 0 {
		t.Errorf("reverb = %+v", w.Reverb)
	}
	for _, key := range []string{`"workers"`, `"laravel"`, `"suggest"`, `"needsInstall"`, `"envOK"`} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Errorf("reply has no %s key: %s", key, rec.Body)
		}
	}
}

func TestWorkersFactReverbOn(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "artisan", "<?php\n")
	writeFile(t, dir, "composer.json", `{"require":{"laravel/reverb":"^1.0"}}`)
	writeFile(t, dir, ".env", "APP_KEY=x\nQUEUE_CONNECTION=sync\nREVERB_APP_KEY=abc\n"+
		"BROADCAST_CONNECTION=reverb\nREVERB_HOST=127.0.0.1\nREVERB_PORT=8101\nREVERB_SCHEME=http\n"+
		"REVERB_SERVER_HOST=127.0.0.1\nREVERB_SERVER_PORT=8101\nVITE_REVERB_HOST=acme.test\nVITE_REVERB_PORT=8443\nVITE_REVERB_SCHEME=http\n")
	d, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindPHP})
	d.cfg.HTTPSPort = 8443
	d.certHosts = map[string]bool{"acme.test": true}
	d.cfg.Reverb = map[string]bool{"acme": true}
	d.cfg.ReverbPorts = map[string]int{"acme": 8101}

	var got siteDetail
	json.Unmarshal(call(mux, "GET", "/api/sites/detail?site=acme.test", "").Body.Bytes(), &got)
	q, r := got.Workers.Queue, got.Workers.Reverb
	if !q.Inline || q.Suggest || q.Note != "Jobs run inline (QUEUE_CONNECTION=sync)" {
		t.Errorf("queue = %+v", q)
	}
	if !r.On || r.Suggest || r.NeedsInstall || r.Port != 8101 || r.URL != "wss://acme.test:8443/app" {
		t.Errorf("reverb = %+v", r)
	}
	if r.EnvOK || len(r.EnvMismatch) != 1 || r.EnvMismatch[0] != "VITE_REVERB_SCHEME" {
		t.Errorf("env check: ok %v, mismatch %v", r.EnvOK, r.EnvMismatch)
	}
}

func TestDetailSizesRefresh(t *testing.T) {
	_, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: t.TempDir(), Kind: sites.KindPHP})
	if rec := call(mux, "POST", "/api/sites/sizes", `{"site":"acme.test"}`); rec.Code != http.StatusOK {
		t.Errorf("refresh: status %d", rec.Code)
	}
	if rec := call(mux, "POST", "/api/sites/sizes", `{"site":"gone.test"}`); rec.Code != http.StatusNotFound {
		t.Errorf("refresh gone: status %d, want 404", rec.Code)
	}
}

func TestInstallBusy(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", "{}")
	d, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindPHP})
	d.installJob.running = true
	rec := call(mux, "POST", "/api/sites/install", `{"site":"acme.test","kind":"node"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "another install is still running") {
		t.Errorf("status %d %q, want 409 busy", rec.Code, rec.Body)
	}
}

func TestInstallBadKind(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", "{}")
	_, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindPHP})
	for body, want := range map[string]int{
		`{"site":"acme.test","kind":"pip"}`:      http.StatusBadRequest,
		`{"site":"acme.test","kind":"composer"}`: http.StatusBadRequest, // no composer.json
		`{"site":"gone.test","kind":"node"}`:     http.StatusNotFound,
	} {
		if rec := call(mux, "POST", "/api/sites/install", body); rec.Code != want {
			t.Errorf("%s: status %d, want %d", body, rec.Code, want)
		}
	}
}

// A package installed outside the dashboard (in a terminal) is measured
// again instead of showing the old 0 B.
func TestDetailRemeasuresWhenPackagesAppear(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", "{}")
	d, mux := detailFixture(t, sites.Site{Name: "acme", Host: "acme.test", Path: dir, Kind: sites.KindNode})
	d.sizes.get(dir)
	deadline := time.Now().Add(2 * time.Second)
	for d.sizes.get(dir).State != "done" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	writeFile(t, dir, "node_modules/x/index.js", "module.exports = 1")
	var got siteDetail
	json.Unmarshal(call(mux, "GET", "/api/sites/detail?site=acme.test", "").Body.Bytes(), &got)
	if got.Size.State != "measuring" {
		t.Errorf("size.state = %q after node_modules appeared, want measuring", got.Size.State)
	}
}

// A failed composer install ends with a generic hint; the job shows the
// line that says what went wrong.
func TestLastLineSkipsComposerHint(t *testing.T) {
	out := "Loading composer repositories\r\n  Problem 1\r\n    - Root composer.json requires acme/nope, it could not be found in any version.\r\n\r\nPotential causes:\r\n - A typo in the package name\r\n - It's a private package and you forgot to add a custom repository to find it\r\n\r\nRead <https://getcomposer.org/doc/articles/troubleshooting.md> for further common problems.\r\n"
	if got, want := lastLine(out), "- Root composer.json requires acme/nope, it could not be found in any version."; got != want {
		t.Errorf("lastLine = %q, want %q", got, want)
	}
}

func TestSiteDetailToolchain(t *testing.T) {
	oldGo, oldRust, oldBT := findGo, rustVersion, haveBuildTools
	dropToolchainCache()
	t.Cleanup(func() { findGo, rustVersion, haveBuildTools = oldGo, oldRust, oldBT; dropToolchainCache() })
	findGo = func() (string, string) { return `C:\go\bin\go.exe`, "1.26.1" }
	rustVersion = func() string { return "1.100.1" }
	haveBuildTools = func() bool { return false }

	goDir, rustDir, phpDir := t.TempDir(), t.TempDir(), t.TempDir()
	d, _ := detailFixture(t,
		sites.Site{Name: "g", Host: "g.test", Path: goDir, Kind: sites.KindGo},
		sites.Site{Name: "r", Host: "r.test", Path: rustDir, Kind: sites.KindRust},
		sites.Site{Name: "p", Host: "p.test", Path: phpDir, Kind: sites.KindPHP})
	g := d.siteDetail(d.sites[0]).Toolchain
	if g == nil || g.Name != "Go" || g.Version != "1.26.1" || g.Need != "1.27" || g.OK || g.Missing != "toolchain" {
		t.Errorf("go toolchain = %+v", g)
	}
	r := d.siteDetail(d.sites[1]).Toolchain
	if r == nil || r.Name != "Rust" || r.Need != "1.99" || r.OK || r.Missing != "build-tools" {
		t.Errorf("rust toolchain = %+v", r)
	}
	haveBuildTools = func() bool { return true }
	dropToolchainCache()
	if r = d.siteDetail(d.sites[1]).Toolchain; !r.OK || r.Missing != "" {
		t.Errorf("rust with build tools = %+v", r)
	}
	if p := d.siteDetail(d.sites[2]).Toolchain; p != nil {
		t.Errorf("php toolchain = %+v, want nil", p)
	}
}

func TestToolchainInstallBadName(t *testing.T) {
	d := &daemon{cfg: config.Default()}
	mux := http.NewServeMux()
	d.versionRoutes(mux)
	if rec := call(mux, "POST", "/api/toolchain/install", `{"name":"php"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400", rec.Code)
	}
}

func TestToolchainRoutes(t *testing.T) {
	oldGo, oldRust, oldBT := findGo, rustVersion, haveBuildTools
	dropToolchainCache()
	t.Cleanup(func() { findGo, rustVersion, haveBuildTools = oldGo, oldRust, oldBT; dropToolchainCache() })
	findGo = func() (string, string) { return `C:\go\bin\go.exe`, "1.27.3" }
	rustVersion = func() string { return "1.100.1" }
	haveBuildTools = func() bool { return false }
	d := &daemon{cfg: config.Default()}
	mux := http.NewServeMux()
	d.versionRoutes(mux)

	rec := call(mux, "GET", "/api/toolchain", "")
	var got map[string]*toolchainFact
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("toolchain: %d %v %s", rec.Code, err, rec.Body)
	}
	if g := got["go"]; g == nil || !g.OK || g.Version != "1.27.3" {
		t.Errorf("go = %+v", g)
	}
	if r := got["rust"]; r == nil || r.OK || r.Missing != "build-tools" {
		t.Errorf("rust = %+v", r)
	}

	d.installJob.mu.Lock()
	d.installJob.running = true
	d.installJob.mu.Unlock()
	if rec := call(mux, "POST", "/api/toolchain/install", `{"name":"go"}`); rec.Code != http.StatusConflict {
		t.Errorf("install while a job runs: status %d, want 409", rec.Code)
	}
}

func TestToolchainProbesAreCached(t *testing.T) {
	oldGo, oldRust, oldBT, oldNow := findGo, rustVersion, haveBuildTools, toolNow
	dropToolchainCache()
	t.Cleanup(func() {
		findGo, rustVersion, haveBuildTools, toolNow = oldGo, oldRust, oldBT, oldNow
		dropToolchainCache()
	})
	now := time.Unix(1000, 0)
	toolNow = func() time.Time { return now }
	calls := 0
	findGo = func() (string, string) { calls++; return "go.exe", "1.27.3" }
	rustVersion = func() string { calls++; return "1.100.1" }
	haveBuildTools = func() bool { calls++; return true }

	for i := 0; i < 3; i++ {
		toolchainFor(sites.KindGo, "")
		toolchainFor(sites.KindRust, "")
	}
	if calls != 3 {
		t.Fatalf("probes ran %d times for 6 facts, want 3", calls)
	}
	now = now.Add(toolchainTTL - time.Second)
	toolchainFor(sites.KindGo, "")
	if calls != 3 {
		t.Errorf("probed again inside the TTL (%d calls)", calls)
	}
	now = now.Add(2 * time.Second)
	toolchainFor(sites.KindGo, "")
	if calls != 4 {
		t.Errorf("calls = %d after the TTL, want 4", calls)
	}
	dropToolchainCache()
	toolchainFor(sites.KindRust, "")
	if calls != 6 {
		t.Errorf("calls = %d after a drop, want 6", calls)
	}
}

func TestToolchainInstallDropsCache(t *testing.T) {
	oldGo := findGo
	dropToolchainCache()
	t.Cleanup(func() { findGo = oldGo; dropToolchainCache() })
	findGo = func() (string, string) { return "go.exe", "1.26.0" }
	if g := toolchainFor(sites.KindGo, ""); g.OK {
		t.Fatalf("go = %+v", g)
	}
	findGo = func() (string, string) { return "go.exe", "1.27.3" }
	if g := toolchainFor(sites.KindGo, ""); g.OK {
		t.Fatal("expected the cached old version")
	}
	dropToolchainCache() // what the install job's after hook does
	if g := toolchainFor(sites.KindGo, ""); !g.OK {
		t.Errorf("go = %+v after drop", g)
	}
}

// A Go app whose Reverb credentials are empty is not "set up": the missing
// keys show as a mismatch so the Set up .env button appears.
func TestGoReverbEnvNeedsCredentials(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".env", "APP_KEY=x\nREVERB_APP_ID=\nREVERB_APP_KEY=\nREVERB_APP_SECRET=s3\n"+
		"BROADCAST_CONNECTION=reverb\nREVERB_HOST=127.0.0.1\nREVERB_PORT=8101\nREVERB_SCHEME=http\n"+
		"REVERB_SERVER_HOST=127.0.0.1\nREVERB_SERVER_PORT=8101\nVITE_REVERB_HOST=g.test\nVITE_REVERB_PORT=8443\nVITE_REVERB_SCHEME=http\n")
	d, mux := detailFixture(t, sites.Site{Name: "g", Host: "g.test", Path: dir, Kind: sites.KindGo})
	d.cfg.HTTPSPort = 8443
	d.certHosts = map[string]bool{"g.test": true}
	d.cfg.Reverb = map[string]bool{"g": true}
	d.cfg.ReverbPorts = map[string]int{"g": 8101}

	var got siteDetail
	json.Unmarshal(call(mux, "GET", "/api/sites/detail?site=g.test", "").Body.Bytes(), &got)
	r := got.Workers.Reverb
	want := []string{"VITE_REVERB_SCHEME", "REVERB_APP_ID", "REVERB_APP_KEY"}
	if r.EnvOK || !reflect.DeepEqual(r.EnvMismatch, want) {
		t.Errorf("env check: ok %v, mismatch %v, want %v", r.EnvOK, r.EnvMismatch, want)
	}
}
