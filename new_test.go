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
		{args: []string{"shop", "laravel-react", "--db", "pgsql", "--php=8.4"}, name: "shop", starter: "laravel", db: "postgres", php: "8.4"},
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
	var names []string
	for _, s := range starters {
		names = append(names, s.name)
	}
	if got := strings.Join(names, " "); got != "laravel laravel-go laravel-rust wordpress php vite" {
		t.Errorf("starters = %s", got)
	}
	if !starterByName("laravel").laravel() || starterByName("laravel-go").laravel() {
		t.Error("laravel() should be true only for the laravel starter")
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
	for _, want := range []string{"laravel (default), laravel-go, laravel-rust, wordpress, php, vite", "--go|--rust",
		"[--kit react|vue|svelte|livewire | --using vendor/package]", "[--boost|--no-boost]"} {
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
	var cliArgs []string
	laravelCLINew = func(r *runner, parent string, args []string) error {
		cliArgs = args
		dir := filepath.Join(parent, args[1])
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
	if !slices.Equal(cliArgs, []string{"new", "shop", "--go"}) {
		t.Errorf("CLI args = %q", cliArgs)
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
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"demo", "php"}) })
	if err != nil {
		t.Fatalf("cmdNew: %v", err)
	}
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

func TestLaravelNewArgs(t *testing.T) {
	cases := []struct {
		args []string
		db   string
		want string
	}{
		{nil, "mariadb", "new shop --php --database mariadb --pest --boost --no-node"},
		{[]string{"--kit", "livewire", "--auth", "workos", "--teams", "--livewire-class-components", "--tests", "phpunit", "--no-boost"}, "postgres",
			"new shop --php --database pgsql --livewire --workos --teams --livewire-class-components --phpunit --no-boost --npm"},
		{[]string{"--using", "acme/kit"}, "sqlite", "new shop --php --database sqlite --using acme/kit --pest --boost --npm"},
		{[]string{"--kit", "react", "--auth", "none"}, "mariadb", "new shop --php --database mariadb --react --no-authentication --pest --boost --npm"},
	}
	for _, c := range cases {
		o, err := parseNew(append([]string{"shop"}, c.args...))
		if err != nil {
			t.Errorf("parseNew(%q): %v", c.args, err)
			continue
		}
		if got := strings.Join(laravelNewArgs("shop", c.db, o), " "); got != c.want {
			t.Errorf("laravelNewArgs(%q, %s) =\n %s\nwant\n %s", c.args, c.db, got, c.want)
		}
	}
}

func TestParseNewLaravelDefaults(t *testing.T) {
	o, err := parseNew([]string{"shop"})
	if err != nil || o.auth != "laravel" || o.tests != "pest" || o.boost != "yes" {
		t.Errorf("parseNew(shop) = %+v, %v", o, err)
	}
}

func TestParseNewKitAliases(t *testing.T) {
	for alias, kit := range map[string]string{"laravel-react": "react", "laravel-vue": "vue", "laravel-livewire": "livewire"} {
		o, err := parseNew([]string{"shop", alias})
		if err != nil || o.starter != "laravel" || o.kit != kit {
			t.Errorf("parseNew(shop %s) = %+v, %v", alias, o, err)
		}
	}
	_, err := parseNew([]string{"shop", "laravel-vue", "--kit", "react"})
	if err == nil || err.Error() != "laravel-vue already picks the vue kit; leave out --kit or use the laravel starter" {
		t.Errorf("laravel-vue --kit react: %v", err)
	}
	if o, err := parseNew([]string{"shop", "laravel-vue", "--kit", "vue"}); err != nil || o.kit != "vue" {
		t.Errorf("laravel-vue --kit vue = %+v, %v", o, err)
	}
}

func TestParseNewLaravelChoicesAccepted(t *testing.T) {
	for _, args := range [][]string{
		{"shop", "laravel", "--kit=svelte", "--auth", "workos", "--teams"},
		{"--teams", "shop", "--kit", "livewire", "--livewire-class-components", "--boost", "--boost"},
		{"shop", "--using", "acme/starter-kit.v2", "--tests", "phpunit", "--no-boost"},
		{"shop", "--kit", "react", "--auth", "laravel", "--teams", "--in", `C:\work`},
	} {
		if o, err := parseNew(args); err != nil {
			t.Errorf("parseNew(%q) = %+v, %v", args, o, err)
		}
	}
}

func TestParseNewLaravelChoicesRefused(t *testing.T) {
	for _, args := range [][]string{
		{"shop", "--teams"},
		{"shop", "--teams", "--kit", "react", "--auth", "none"},
		{"shop", "--auth", "workos"},
		{"shop", "--using", "acme/kit", "--kit", "react"},
		{"shop", "--using", "notapackage"},
		{"shop", "--using", "a/b c"},
		{"shop", "--using", "-x/y"},
		{"shop", "--livewire-class-components", "--kit", "vue"},
		{"shop", "--kit", "angular"},
		{"shop", "--tests", "jest"},
		{"shop", "wordpress", "--kit", "react"},
		{"shop", "php", "--kit", "react"},
		{"shop", "vite", "--kit", "react"},
		{"shop", "laravel-go", "--kit", "react"},
		{"shop", "--go", "--no-boost"},
		{"shop", "--boost", "--no-boost"},
		{"shop", "--teams=yes", "--kit", "react"},
		{"shop", "--kit"},
	} {
		if o, err := parseNew(args); err == nil {
			t.Errorf("parseNew(%q) = %+v, want an error", args, o)
		}
	}
}

// laravelSetup fakes a PHP, Node and Composer install, the Laravel CLI, the
// database seams and the hosts step, so cmdNew runs no real tool.
func laravelSetup(t *testing.T) (calls *[]string, sites string) {
	t.Helper()
	calls = goRustFakes(t)
	_, sites = goRustConfig(t)
	for _, f := range []string{
		filepath.Join(config.BinDir("php"), "8.4.0", "php.exe"),
		filepath.Join(config.BinDir("node"), "22.0.0", "node.exe"),
		filepath.Join(config.BinDir("composer"), "2.8.0", "composer.phar"),
	} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldCLI, oldDrop, oldLM, oldRun, oldMiss, oldSync := laravelCLIFn, dropEmptyDBFn, laravelMigrateFn, daemonRunningFn, hostsMissingFn, syncHostsFn
	t.Cleanup(func() {
		laravelCLIFn, dropEmptyDBFn, laravelMigrateFn, daemonRunningFn, hostsMissingFn, syncHostsFn = oldCLI, oldDrop, oldLM, oldRun, oldMiss, oldSync
	})
	laravelCLIFn = func() (string, error) {
		*calls = append(*calls, "ensureCLI")
		return "laravel.exe", nil
	}
	dropEmptyDBFn = func(_ *config.Config, kind, name string) (bool, error) {
		*calls = append(*calls, "dropEmptyDB "+kind+" "+name)
		return true, nil
	}
	laravelMigrateFn = func(r *runner, dir string) error {
		*calls = append(*calls, "migrate laravel")
		return nil
	}
	pickDBFn = func(*config.Config, *starter, string) (string, error) {
		*calls = append(*calls, "pickDB")
		return "mariadb", nil
	}
	daemonRunningFn = func() bool { return false }
	hostsMissingFn = func([]string) []string { return nil }
	syncHostsFn = func([]string, io.Writer) error {
		t.Error("the hosts file was synced")
		return nil
	}
	return calls, sites
}

func TestNewLaravelUsesInstaller(t *testing.T) {
	calls, sites := laravelSetup(t)
	var runs [][]string
	var extra []string
	laravelCLINew = func(r *runner, parent string, args []string) error {
		*calls = append(*calls, "installer")
		runs = append(runs, args)
		extra = r.extraPath
		dir := filepath.Join(parent, args[1])
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "artisan"), nil, 0o644)
		return os.WriteFile(filepath.Join(dir, ".env"), []byte("APP_URL=http://localhost:8000\n"), 0o644)
	}
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"shop", "--kit", "react"}) })
	if err != nil {
		t.Fatalf("cmdNew: %v\n%s", err, out)
	}
	o, _ := parseNew([]string{"shop", "--kit", "react"})
	if len(runs) != 1 || !slices.Equal(runs[0], laravelNewArgs("shop", "mariadb", o)) {
		t.Errorf("installer runs = %q", runs)
	}
	if got := strings.Join(*calls, "|"); got != "pickDB|ensureCLI|createDB mariadb shop|installer|migrate laravel" {
		t.Errorf("calls = %s", got)
	}
	if want := filepath.Join(config.BinDir("composer-shim"), "8.4.0"); !slices.Contains(extra, want) {
		t.Errorf("extraPath %q lacks the composer shim %s", extra, want)
	}
	if !strings.Contains(out, "Running the Laravel installer; Composer and npm take several minutes…") {
		t.Errorf("no installer line:\n%s", out)
	}
	if strings.Contains(out, "kept the") {
		t.Errorf("kept-database line on success:\n%s", out)
	}
	env, _ := os.ReadFile(filepath.Join(sites, "shop", ".env"))
	if !strings.Contains(string(env), "APP_URL=https://shop.test") || !strings.Contains(string(env), "DB_DATABASE=shop") {
		t.Errorf(".env:\n%s", env)
	}
}

func TestNewLaravelFailedInstallerCleansUp(t *testing.T) {
	calls, sites := laravelSetup(t)
	laravelCLINew = func(r *runner, parent string, args []string) error {
		os.MkdirAll(filepath.Join(parent, args[1], "vendor"), 0o755)
		return errors.New("laravel new shop: exit status 1")
	}
	var err error
	captureStdout(t, func() { err = cmdNew([]string{"shop"}) })
	if err == nil || !strings.Contains(err.Error(), "could not create shop") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(sites, "shop")); !os.IsNotExist(statErr) {
		t.Error("the half-made folder is still there")
	}
	n := 0
	for _, c := range *calls {
		if strings.HasPrefix(c, "dropEmptyDB") {
			n++
			if c != "dropEmptyDB mariadb shop" {
				t.Errorf("dropped %s", c)
			}
		}
	}
	if n != 1 {
		t.Errorf("dropEmptyDB calls = %d (%v)", n, *calls)
	}
	if strings.Contains(err.Error(), "kept the") {
		t.Errorf("an empty database was dropped but reported kept: %v", err)
	}
}

func TestNewLaravelFailedInstallerKeepsMigratedDB(t *testing.T) {
	laravelSetup(t)
	dropEmptyDBFn = func(*config.Config, string, string) (bool, error) { return false, nil }
	laravelCLINew = func(r *runner, parent string, args []string) error {
		return errors.New("laravel new shop: exit status 1")
	}
	var err error
	out := captureStdout(t, func() { err = cmdNew([]string{"shop"}) })
	want := "could not create shop: laravel new shop: exit status 1; kept the MariaDB database shop because the installer had already migrated it; drop it before trying again."
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if !strings.Contains(out, "Running the Laravel installer; Composer takes a few minutes…") {
		t.Errorf("no --no-node installer line:\n%s", out)
	}
}

func TestNewLaravelDBCheckedBeforeTools(t *testing.T) {
	calls, _ := laravelSetup(t)
	checkDBFreeFn = func(*config.Config, string, string) error { return errors.New("MariaDB is not running") }
	if err := cmdNew([]string{"shop"}); err == nil {
		t.Fatal("cmdNew succeeded with the database server down")
	}
	if slices.Contains(*calls, "ensureCLI") {
		t.Errorf("tools fetched before the database check: %v", *calls)
	}
}

func TestNewLaravelSQLiteMakesNoDB(t *testing.T) {
	calls, _ := laravelSetup(t)
	pickDBFn = func(*config.Config, *starter, string) (string, error) { return "sqlite", nil }
	laravelCLINew = func(r *runner, parent string, args []string) error {
		return errors.New("laravel new shop: exit status 1")
	}
	captureStdout(t, func() { cmdNew([]string{"shop", "--db", "sqlite"}) })
	for _, c := range *calls {
		if strings.HasPrefix(c, "createDB") || strings.HasPrefix(c, "dropEmptyDB") {
			t.Errorf("SQLite project touched a database server: %v", *calls)
		}
	}
}

func TestWriteComposerShim(t *testing.T) {
	t.Setenv("LAMAN_HOME", t.TempDir())
	for _, v := range []string{"8.3.1", "8.4.0", "8.4.0"} {
		php := `C:\php\` + v + `\php.exe`
		dir, err := writeComposerShim(php, `C:\composer\composer.phar`)
		if err != nil {
			t.Fatal(err)
		}
		if dir != filepath.Join(config.BinDir("composer-shim"), v) {
			t.Errorf("dir = %s", dir)
		}
		b, err := os.ReadFile(filepath.Join(dir, "composer.bat"))
		if err != nil {
			t.Fatal(err)
		}
		if want := `@"` + php + `" "C:\composer\composer.phar" %*` + "\r\n"; string(b) != want {
			t.Errorf("composer.bat = %q, want %q", b, want)
		}
	}
	if v := config.Latest("composer"); v != "" {
		t.Errorf("the shim folder counts as a Composer version: %q", v)
	}
}
