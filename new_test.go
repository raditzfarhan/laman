package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"laman/internal/config"
)

func TestParseNew(t *testing.T) {
	cases := []struct {
		args                   []string
		name, starter, db, php string
		in, template           string
		bad                    bool
	}{
		{args: []string{"shop"}, name: "shop", starter: "laravel"},
		{args: []string{"shop", "WP"}, name: "shop", starter: "wordpress"},
		{args: []string{"shop", "laravel-react", "--db", "pgsql", "--php=8.4"}, name: "shop", starter: "laravel-react", db: "postgres", php: "8.4"},
		{args: []string{"--in", `C:\work`, "acme", "vite", "--template", "vue"}, name: "acme", starter: "vite", in: `C:\work`, template: "vue"},
		{args: []string{"shop", "--db", "mysql"}, name: "shop", starter: "laravel", db: "mariadb"},
		{args: nil, bad: true},
		{args: []string{"a", "b", "c"}, bad: true},
		{args: []string{"shop", "--db"}, bad: true},
		{args: []string{"shop", "--force"}, bad: true},
	}
	for _, c := range cases {
		o, err := parseNew(c.args)
		if c.bad {
			if err == nil {
				t.Errorf("parseNew(%q) = %+v, want an error", c.args, o)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseNew(%q): %v", c.args, err)
			continue
		}
		if o.name != c.name || o.starter != c.starter || o.db != c.db || o.php != c.php || o.in != c.in || o.template != c.template {
			t.Errorf("parseNew(%q) = %+v", c.args, o)
		}
	}
}

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"shop", "acme-api", "app2"} {
		if err := checkName(ok); err != nil {
			t.Errorf("checkName(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Shop", "my shop", "acme_api", "-x", "!!!", strings.Repeat("a", 51)} {
		if err := checkName(bad); err == nil {
			t.Errorf("checkName(%q) accepted it", bad)
		}
	}
	if err := checkName("My Shop"); err == nil || !strings.Contains(err.Error(), `"my-shop"`) {
		t.Errorf("checkName should suggest my-shop, got %v", err)
	}
}

func TestDBName(t *testing.T) {
	if got := dbName("acme-api"); got != "acme_api" {
		t.Errorf("dbName = %q", got)
	}
}

func TestStarters(t *testing.T) {
	for _, s := range starters {
		if starterByName(s.name) == nil {
			t.Errorf("starter %s not found by name", s.name)
		}
		if s.laravel() && (!s.needsDB || s.minPHP == "") {
			t.Errorf("Laravel starter %s should need a database and a minimum PHP", s.name)
		}
	}
	if starterByName("rails") != nil {
		t.Error("unknown starter found")
	}
}

func TestSafeName(t *testing.T) {
	for _, ok := range []string{"react-ts", "vue", "svelte-ts", "lit"} {
		if !safeName(ok) {
			t.Errorf("safeName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "--help", "../x", "a b", `C:\x`, "a;b"} {
		if safeName(bad) {
			t.Errorf("safeName(%q) = true", bad)
		}
	}
}

func TestParseNewGoRust(t *testing.T) {
	for flag, want := range map[string]string{"--go": "laravel-go", "--rust": "laravel-rust"} {
		o, err := parseNew([]string{"shop", flag})
		if err != nil || o.starter != want {
			t.Errorf("parseNew(shop %s) = %+v, %v; want starter %s", flag, o, err, want)
		}
	}
	if _, err := parseNew([]string{"shop", "--go", "--db", "mariadb"}); err == nil || !strings.Contains(err.Error(), "uses PostgreSQL") {
		t.Errorf("--go --db mariadb: got %v", err)
	}
	if _, err := parseNew([]string{"shop", "--go", "--rust"}); err == nil {
		t.Error("--go --rust together was accepted")
	}
}

func TestNewGoRustUsage(t *testing.T) {
	for _, want := range []string{"laravel-go, laravel-rust", "--go|--rust"} {
		if !strings.Contains(newUsage, want) {
			t.Errorf("newUsage lacks %q", want)
		}
	}
}

// goRustFakes replaces everything that would run a real tool or reach a
// database, and records the calls.
func goRustFakes(t *testing.T) (calls *[]string) {
	t.Helper()
	var log []string
	oldCLI, oldPre, oldPick, oldFree, oldCreate, oldMig := laravelCLINew, goRustPrereqs, pickDBFn, checkDBFreeFn, createDBFn, migrateFn
	t.Cleanup(func() {
		laravelCLINew, goRustPrereqs, pickDBFn, checkDBFreeFn, createDBFn, migrateFn = oldCLI, oldPre, oldPick, oldFree, oldCreate, oldMig
	})
	goRustPrereqs = func(cfg *config.Config, lang string) (string, string, []string, error) {
		return "node", "laravel.exe", nil, nil
	}
	pickDBFn = func(*config.Config, *starter, string) (string, error) { return "postgres", nil }
	checkDBFreeFn = func(*config.Config, string, string) error { return nil }
	createDBFn = func(_ *config.Config, kind, name string) error {
		log = append(log, "createDB "+kind+" "+name)
		return nil
	}
	migrateFn = func(r *runner, dir, lang string) error {
		log = append(log, "migrate "+lang)
		return nil
	}
	return &log
}

func goRustConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
	t.Setenv("LAMAN_HOME", t.TempDir())
	sites := t.TempDir()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SitesDir = sites
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return cfg, sites
}

func TestSetupLaravelGoRustEnv(t *testing.T) {
	calls := goRustFakes(t)
	cfg, _ := goRustConfig(t)
	dir := t.TempDir()
	example := "APP_NAME=Shop\nMAIL_MAILER=log\nDATABASE_URL=postgres://x\nAPP_URL=http://localhost\nREDIS_URL=redis://old\nOTHER=1\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &runner{out: &strings.Builder{}}
	notes := setupLaravelGoRust(cfg, r, dir, "https://shop.test", "go", "shop")
	if len(notes) != 0 {
		t.Errorf("notes: %v", notes)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".env"))
	env := string(b)
	for _, want := range []string{
		"DATABASE_URL=postgres://postgres@127.0.0.1:5432/shop",
		"APP_URL=https://shop.test",
		"REDIS_URL=redis://127.0.0.1:6379",
		"APP_NAME=Shop", "MAIL_MAILER=log", "OTHER=1",
	} {
		if !strings.Contains(env, want) {
			t.Errorf(".env lacks %q:\n%s", want, env)
		}
	}
	if got := strings.Join(*calls, "|"); got != "createDB postgres shop|migrate go" {
		t.Errorf("calls = %s", got)
	}
}

func TestMigrateArgs(t *testing.T) {
	if exe, args := migrateCmd("go"); exe != "go" || strings.Join(args, " ") != "run . migrate" {
		t.Errorf("go: %s %v", exe, args)
	}
	if exe, args := migrateCmd("rust"); exe != "cargo" || strings.Join(args, " ") != "run --quiet -- migrate" {
		t.Errorf("rust: %s %v", exe, args)
	}
}

func TestNewGoFailedCLIRemovesFolder(t *testing.T) {
	calls := goRustFakes(t)
	_, sites := goRustConfig(t)
	laravelCLINew = func(r *runner, parent, name, lang string) error {
		dir := filepath.Join(parent, name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module shop\n"), 0o644)
		return errors.New("laravel new: exit status 1")
	}
	err := cmdNew([]string{"shop", "--go"})
	if err == nil || !strings.Contains(err.Error(), "could not create shop") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(sites, "shop")); !os.IsNotExist(statErr) {
		t.Error("the half-made folder is still there")
	}
	if len(*calls) != 0 {
		t.Errorf("calls after a failed CLI: %v", *calls)
	}
}

// newHostsSetup fakes a PHP install, a running daemon, a missing host and a
// hosts sync, so cmdNew never touches the real hosts file or a daemon.
func newHostsSetup(t *testing.T, syncErr error) (synced *[][]string, sites string) {
	t.Helper()
	goRustFakes(t)
	_, sites = goRustConfig(t)
	if err := os.MkdirAll(filepath.Join(config.BinDir("php"), "8.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldRun, oldMiss, oldSync := daemonRunningFn, hostsMissingFn, syncHostsFn
	t.Cleanup(func() { daemonRunningFn, hostsMissingFn, syncHostsFn = oldRun, oldMiss, oldSync })
	daemonRunningFn = func() bool { return true }
	hostsMissingFn = func(names []string) []string { return names }
	var got [][]string
	syncHostsFn = func(names []string, out io.Writer) error {
		got = append(got, names)
		return syncErr
	}
	return &got, sites
}

// captureStdout returns what f writes to os.Stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	return <-done
}

func TestNewAddsHosts(t *testing.T) {
	synced, _ := newHostsSetup(t, nil)
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"demo", "php"}) })
	if err != nil {
		t.Fatalf("cmdNew: %v\n%s", err, out)
	}
	if len(*synced) != 1 || !slices.Contains((*synced)[0], "demo.test") {
		t.Errorf("sync calls = %v", *synced)
	}
	if strings.Contains(out, "If the address does not open yet") {
		t.Errorf("old hint still printed:\n%s", out)
	}
}

func TestNewNoHostsSkips(t *testing.T) {
	synced, _ := newHostsSetup(t, nil)
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"demo", "php", "--no-hosts"}) })
	if err != nil {
		t.Fatalf("cmdNew: %v\n%s", err, out)
	}
	if len(*synced) != 0 {
		t.Errorf("sync called with --no-hosts: %v", *synced)
	}
	if !strings.Contains(out, "laman hosts") {
		t.Errorf("no hint about laman hosts:\n%s", out)
	}
}

func TestNewHostsNothingMissingSkips(t *testing.T) {
	synced, _ := newHostsSetup(t, nil)
	hostsMissingFn = func([]string) []string { return nil }
	out := captureStdout(t, func() { cmdNew([]string{"demo", "php"}) })
	if len(*synced) != 0 {
		t.Errorf("sync called though nothing is missing:\n%s", out)
	}
}

func TestNewHostsDeclinedKeepsProject(t *testing.T) {
	synced, sites := newHostsSetup(t, errors.New("elevation was cancelled or failed"))
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"demo", "php"}) })
	if err != nil {
		t.Fatalf("cmdNew: %v", err)
	}
	if len(*synced) != 1 {
		t.Errorf("sync calls = %v", *synced)
	}
	if _, statErr := os.Stat(filepath.Join(sites, "demo")); statErr != nil {
		t.Errorf("project folder missing: %v", statErr)
	}
	if want := "The hosts file was not updated, so https://demo.test will not open yet."; !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
}

func TestParseNewNoHosts(t *testing.T) {
	o, err := parseNew([]string{"shop", "--no-hosts"})
	if err != nil || !o.noHosts {
		t.Errorf("parseNew(--no-hosts) = %+v, %v", o, err)
	}
	if _, err := parseNew([]string{"shop", "--no-hosts=x"}); err == nil {
		t.Error("--no-hosts=x was accepted")
	}
	if !strings.Contains(newUsage, "[--no-hosts]") {
		t.Error("newUsage lacks --no-hosts")
	}
}
