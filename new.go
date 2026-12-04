package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"laman/internal/client"
	"laman/internal/config"
	"laman/internal/hosts"
	"laman/internal/install"
	"laman/internal/sites"
)

// `laman new` starts a project in a project folder with laman's own PHP,
// Composer and Node, so it runs at <name>.test straight away. Laravel and
// WordPress also get a database on laman's MariaDB or PostgreSQL and their
// settings pointed at laman's servers.

type starter struct {
	name, title string
	needsDB     bool
	minPHP      string
	lang        string // "go" or "rust" for the Laravel CLI starters
}

var starters = []starter{
	{name: "laravel", title: "Laravel", needsDB: true, minPHP: "8.3"},
	{name: "laravel-go", title: "Laravel for Go", needsDB: true, lang: "go"},
	{name: "laravel-rust", title: "Laravel for Rust", needsDB: true, lang: "rust"},
	{name: "wordpress", title: "WordPress", needsDB: true},
	{name: "php", title: "plain PHP"},
	{name: "vite", title: "a Vite app"},
}

func starterByName(name string) *starter {
	for i := range starters {
		if starters[i].name == name {
			return &starters[i]
		}
	}
	return nil
}

// laravel is the PHP Laravel starter, made with the Laravel installer.
func (s *starter) laravel() bool { return s.name == "laravel" }

// laravelish is any Laravel flavour: PHP, Go or Rust.
func (s *starter) laravelish() bool { return s.laravel() || s.lang != "" }

// kitAliases are the old starter names for Laravel with a starter kit.
var kitAliases = map[string]string{"laravel-react": "react", "laravel-vue": "vue", "laravel-livewire": "livewire"}

// usingPattern is a Composer package name for --using: vendor/package.
var usingPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*$`)

// newOpts is what `laman new` was asked for.
type newOpts struct {
	name, starter, db, php, in, template string
	lang                                 string // "go" or "rust" from --go or --rust
	noHosts                              bool   // --no-hosts: leave the hosts file alone

	// The Laravel installer's choices, for the laravel starter only.
	kit, auth, using, tests, boost string // boost is "yes" or "no"
	teams, livewireClass           bool
}

const newUsage = `usage: laman new <name> [starter] [--go|--rust] [--db mariadb|postgres|sqlite] [--php 8.4] [--in <project folder>] [--no-hosts] [--template react-ts]
       Laravel: [--kit react|vue|svelte|livewire | --using vendor/package] [--auth laravel|workos|none] [--teams] [--livewire-class-components] [--tests pest|phpunit] [--boost|--no-boost]
starters: laravel (default), laravel-go, laravel-rust, wordpress, php, vite`

func parseNew(args []string) (*newOpts, error) {
	o := &newOpts{}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasVal := strings.Cut(a, "=")
		switch key {
		case "--go", "--rust":
			if hasVal {
				return nil, fmt.Errorf("%s does not take a value\n%s", key, newUsage)
			}
			lang := strings.TrimPrefix(key, "--")
			if o.lang != "" && o.lang != lang {
				return nil, errors.New("pick --go or --rust, not both")
			}
			o.lang = lang
		case "--no-hosts":
			if hasVal {
				return nil, fmt.Errorf("%s does not take a value\n%s", key, newUsage)
			}
			o.noHosts = true
		case "--teams", "--livewire-class-components", "--boost", "--no-boost":
			if hasVal {
				return nil, fmt.Errorf("%s does not take a value\n%s", key, newUsage)
			}
			switch key {
			case "--teams":
				o.teams = true
			case "--livewire-class-components":
				o.livewireClass = true
			default:
				boost := map[string]string{"--boost": "yes", "--no-boost": "no"}[key]
				if o.boost != "" && o.boost != boost {
					return nil, errors.New("pick --boost or --no-boost, not both")
				}
				o.boost = boost
			}
		case "--db", "--php", "--in", "--template", "--kit", "--using", "--auth", "--tests":
			if !hasVal {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("%s needs a value\n%s", key, newUsage)
				}
				i++
				val = args[i]
			}
			switch key {
			case "--db":
				o.db = val
			case "--php":
				o.php = val
			case "--in":
				o.in = val
			case "--template":
				o.template = val
			case "--kit":
				o.kit = strings.ToLower(val)
			case "--using":
				o.using = val
			case "--auth":
				o.auth = strings.ToLower(val)
			case "--tests":
				o.tests = strings.ToLower(val)
			}
		default:
			if strings.HasPrefix(a, "-") {
				return nil, fmt.Errorf("unknown option %s\n%s", a, newUsage)
			}
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 || len(pos) > 2 {
		return nil, errors.New(newUsage)
	}
	o.name = pos[0]
	o.starter = "laravel"
	if len(pos) == 2 {
		o.starter = strings.ToLower(pos[1])
	}
	if o.starter == "wp" {
		o.starter = "wordpress"
	}
	if kit, ok := kitAliases[o.starter]; ok {
		if o.kit != "" && o.kit != kit {
			return nil, fmt.Errorf("%s already picks the %s kit; leave out --kit or use the laravel starter", o.starter, kit)
		}
		o.starter, o.kit = "laravel", kit
	}
	if o.lang != "" {
		if len(pos) == 2 && o.starter != "laravel-"+o.lang {
			return nil, fmt.Errorf("--%s goes with the laravel-%s starter, not %s", o.lang, o.lang, o.starter)
		}
		o.starter = "laravel-" + o.lang
	}
	switch o.db {
	case "postgresql", "pgsql", "pg":
		o.db = "postgres"
	case "mysql":
		o.db = "mariadb"
	}
	if st := starterByName(o.starter); st != nil && st.lang != "" && o.db != "" && o.db != "postgres" {
		return nil, fmt.Errorf("%s uses PostgreSQL; leave out --db", st.title)
	}
	if err := checkLaravelChoices(starterByName(o.starter), o); err != nil {
		return nil, err
	}
	return o, nil
}

// checkLaravelChoices refuses installer choices that do not go together or
// that were given for another starter, then fills in the installer's
// defaults for the laravel starter. An unknown starter is left to cmdNew.
func checkLaravelChoices(st *starter, o *newOpts) error {
	if st == nil {
		return nil
	}
	if !st.laravel() {
		for _, f := range []struct {
			flag string
			set  bool
		}{
			{"--kit", o.kit != ""}, {"--using", o.using != ""}, {"--auth", o.auth != ""},
			{"--teams", o.teams}, {"--livewire-class-components", o.livewireClass},
			{"--tests", o.tests != ""}, {"--boost", o.boost == "yes"}, {"--no-boost", o.boost == "no"},
		} {
			if f.set {
				return fmt.Errorf("%s only goes with the laravel starter, not %s", f.flag, st.name)
			}
		}
		return nil
	}
	switch o.kit {
	case "", "react", "vue", "svelte", "livewire":
	default:
		return fmt.Errorf("unknown kit %q; use react, vue, svelte or livewire", o.kit)
	}
	if o.using != "" {
		if o.kit != "" {
			return errors.New("pick --kit or --using, not both")
		}
		if !usingPattern.MatchString(o.using) {
			return fmt.Errorf("--using takes a Composer package as vendor/package in lowercase, e.g. acme/starter-kit, not %q", o.using)
		}
	}
	switch o.auth {
	case "", "laravel", "workos", "none":
	default:
		return fmt.Errorf("unknown --auth %q; use laravel, workos or none", o.auth)
	}
	if o.auth != "" && o.kit == "" {
		return errors.New("--auth needs a starter kit; add --kit react, vue, svelte or livewire")
	}
	if o.teams && (o.kit == "" || o.auth == "none") {
		return errors.New("--teams needs a starter kit with authentication; add --kit and leave out --auth none")
	}
	if o.livewireClass && o.kit != "livewire" {
		return errors.New("--livewire-class-components goes with --kit livewire")
	}
	switch o.tests {
	case "", "pest", "phpunit":
	default:
		return fmt.Errorf("unknown --tests %q; use pest or phpunit", o.tests)
	}
	if o.auth == "" {
		o.auth = "laravel"
	}
	if o.tests == "" {
		o.tests = "pest"
	}
	if o.boost == "" {
		o.boost = "yes"
	}
	return nil
}

// laravelNewArgs is the Laravel installer's command line after the exe.
// Every question the installer could ask is answered here.
func laravelNewArgs(name, db string, o *newOpts) []string {
	driver := map[string]string{"mariadb": "mariadb", "postgres": "pgsql", "sqlite": "sqlite"}[db]
	args := []string{"new", name, "--php", "--database", driver}
	switch {
	case o.kit != "":
		args = append(args, "--"+o.kit)
	case o.using != "":
		args = append(args, "--using", o.using)
	}
	switch o.auth {
	case "workos":
		args = append(args, "--workos")
	case "none":
		args = append(args, "--no-authentication")
	}
	if o.teams {
		args = append(args, "--teams")
	}
	if o.livewireClass {
		args = append(args, "--livewire-class-components")
	}
	if o.tests == "phpunit" {
		args = append(args, "--phpunit")
	} else {
		args = append(args, "--pest")
	}
	if o.boost == "no" {
		args = append(args, "--no-boost")
	} else {
		args = append(args, "--boost")
	}
	if o.kit != "" || o.using != "" {
		args = append(args, "--npm")
	} else {
		args = append(args, "--no-node")
	}
	return args
}

// checkName accepts a folder name that is also a usable site name.
func checkName(name string) error {
	if name == "" {
		return errors.New("give the project a name, e.g. `laman new shop`")
	}
	if s := sites.Slug(name); s != name {
		if s == "" {
			return fmt.Errorf("%q has no letters or digits to use as a name", name)
		}
		return fmt.Errorf("use lowercase letters, digits and dashes for the name, e.g. %q", s)
	}
	if len(name) > 50 {
		return errors.New("keep the name to 50 characters or fewer")
	}
	return nil
}

// dbName turns a project name into a database name.
func dbName(name string) string { return strings.ReplaceAll(name, "-", "_") }

func cmdNew(args []string) error {
	o, err := parseNew(args)
	if err != nil {
		return err
	}
	st := starterByName(o.starter)
	if st == nil {
		return fmt.Errorf("unknown starter %q\n%s", o.starter, newUsage)
	}
	if err := checkName(o.name); err != nil {
		return err
	}
	if o.template != "" && st.name != "vite" {
		return errors.New("--template only goes with the vite starter")
	}
	cfg, err := loadOrInit()
	if err != nil {
		return err
	}

	// Where it goes.
	parent := cfg.SitesDir
	if o.in != "" {
		abs, err := filepath.Abs(o.in)
		if err != nil {
			return err
		}
		parent = ""
		for _, d := range cfg.SitesDirs() {
			if strings.EqualFold(filepath.Clean(d), filepath.Clean(abs)) {
				parent = d
			}
		}
		if parent == "" {
			return fmt.Errorf("%s is not one of your project folders (see `laman folders`)", abs)
		}
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(parent, o.name)
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("%s already exists", dest)
	}
	siteName := o.name
	for _, f := range cfg.Folders() {
		if strings.EqualFold(filepath.Clean(f.Dir), filepath.Clean(parent)) && f.Prefix != "" {
			siteName = f.Prefix + "-" + o.name
		}
	}
	for _, s := range discover(cfg) {
		if s.Name == siteName {
			return fmt.Errorf("there is already a site called %s (%s)", s.Host, s.Path)
		}
	}
	for _, a := range install.AppCatalog {
		if a.Name == siteName || siteName == "db" {
			return fmt.Errorf("%s.%s is taken by a laman app; pick another name", siteName, cfg.TLD)
		}
	}

	// Which PHP.
	php := cfg.DefaultPHP()
	if st.lang != "" {
		if o.php != "" {
			return fmt.Errorf("%s does not use PHP; leave out --php", st.title)
		}
		php = ""
	} else if o.php != "" {
		if php = config.Match("php", o.php); php == "" {
			return fmt.Errorf("PHP %s is not installed; run `laman install php %s`", o.php, o.php)
		}
	}
	if st.name != "vite" && st.lang == "" && php == "" {
		return errors.New("no PHP installed; run `laman install php`")
	}
	if st.minPHP != "" && !install.PHPFits(php, ">="+st.minPHP) {
		return fmt.Errorf("%s needs PHP %s or newer and this would use %s; add --php with a newer installed version, or run `laman install php`", st.title, st.minPHP, php)
	}
	phpExe := ""
	if php != "" {
		phpExe = filepath.Join(config.BinDir("php"), php, "php.exe")
	}

	// Which Node, for Vite and the starter kits' front-end build.
	nodeDir := install.NodeDir(cfg.DefaultNode())
	kitted := st.laravel() && (o.kit != "" || o.using != "")
	if (st.name == "vite" || kitted) && nodeDir == "" {
		return errors.New("this starter needs Node; run `laman install node`")
	}

	// Go and Rust: Node, the language's toolchain and the Laravel CLI.
	var extraPath []string
	if st.lang != "" {
		if nodeDir, _, extraPath, err = goRustPrereqs(cfg, st.lang); err != nil {
			return err
		}
	}

	// Which database.
	db := ""
	if st.needsDB {
		want := o.db
		if st.lang != "" {
			want = "postgres"
		}
		if db, err = pickDBFn(cfg, st, want); err != nil {
			return err
		}
		if db != "sqlite" {
			if err := checkDBFreeFn(cfg, db, dbName(o.name)); err != nil {
				return err
			}
		}
	} else if o.db != "" {
		return fmt.Errorf("the %s starter does not use a database; leave out --db", st.name)
	}

	// Laravel: the installer, and a `composer` command for it to run.
	if st.laravel() {
		if _, err := laravelCLIFn(); err != nil {
			return err
		}
		shim, err := composerShim(phpExe)
		if err != nil {
			return err
		}
		extraPath = append(extraPath, shim)
	}

	log, err := openNewLog()
	if err != nil {
		return err
	}
	defer log.Close()
	out := io.MultiWriter(os.Stdout, log)
	fmt.Fprintf(out, "Creating %s (%s) in %s\n", o.name, st.title, dest)
	r := &runner{out: out, phpExe: phpExe, node: nodeDir, extraPath: extraPath, dropComposer: st.lang != ""}

	// Make the files. If this fails, nothing of the new folder is kept.
	var made error
	createdDB := false
	switch {
	case st.lang != "":
		made = laravelCLINew(r, parent, []string{"new", o.name, "--" + st.lang})
	case st.laravel():
		// The installer migrates by itself, so the database comes first.
		if db != "sqlite" {
			if err := createDBFn(cfg, db, dbName(o.name)); err != nil {
				return fmt.Errorf("could not create the %s database %s: %v", serverTitle(db), dbName(o.name), err)
			}
			createdDB = true
			fmt.Fprintf(out, "Created the %s database %s\n", serverTitle(db), dbName(o.name))
		}
		// Without a terminal the installer prints only a closing line.
		if kitted {
			fmt.Fprintln(out, "Running the Laravel installer; Composer and npm take several minutes…")
		} else {
			fmt.Fprintln(out, "Running the Laravel installer; Composer takes a few minutes…")
		}
		made = laravelCLINew(r, parent, laravelNewArgs(o.name, db, o))
	case st.name == "wordpress":
		_, made = install.WordPress(dest)
	case st.name == "php":
		made = writePlainPHP(dest, o.name)
	case st.name == "vite":
		tpl := o.template
		if tpl == "" {
			tpl = "react-ts"
		}
		if !safeName(tpl) {
			return fmt.Errorf("unexpected template name %q", tpl)
		}
		if made = r.npm(parent, "create", "vite@latest", o.name, "--", "--template", tpl, "--no-interactive", "--no-immediate"); made == nil {
			if _, err := os.Stat(filepath.Join(dest, "package.json")); err != nil {
				made = errors.New("create-vite finished without making package.json")
			}
		}
	}
	if made != nil {
		if rmErr := os.RemoveAll(dest); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			fmt.Fprintf(out, "Could not remove the half-made %s: %v\n", dest, rmErr)
		}
		kept := ""
		if createdDB {
			if dropped, err := dropEmptyDBFn(cfg, db, dbName(o.name)); err != nil {
				kept = fmt.Sprintf("; could not drop the %s database %s (%v); drop it before trying again.", serverTitle(db), dbName(o.name), err)
			} else if !dropped {
				kept = fmt.Sprintf("; kept the %s database %s because the installer had already migrated it; drop it before trying again.", serverTitle(db), dbName(o.name))
			}
		}
		return fmt.Errorf("could not create %s: %v%s (full output in %s)", o.name, firstLine(made), kept, log.Name())
	}

	// From here on the project exists; a failed step is reported, not undone.
	host := siteName + "." + cfg.TLD
	url := strings.TrimSuffix(appURL(cfg, siteName), "/")
	var notes []string
	switch {
	case st.lang != "":
		notes = append(notes, setupLaravelGoRust(cfg, r, dest, url, st.lang, dbName(o.name))...)
	case st.laravel():
		notes = append(notes, setupLaravel(cfg, r, dest, url, db, dbName(o.name))...)
	case st.name == "wordpress":
		notes = append(notes, setupWordPress(cfg, r.out, dest, dbName(o.name))...)
	case st.name == "vite":
		if err := r.npm(dest, "install"); err != nil {
			notes = append(notes, "npm install failed; run `laman npm install` in the project")
		}
	}

	if o.php != "" && php != cfg.DefaultPHP() {
		cfg.Isolated[siteName] = php
		if err := cfg.Save(); err != nil {
			notes = append(notes, fmt.Sprintf("could not pin %s to PHP %s: %v", host, php, err))
		}
	}
	notifyDaemon()
	running := daemonRunningFn()
	if st.lang != "" && running {
		if _, err := client.Do("POST", "/api/dev/start", map[string]string{"site": host}); err != nil {
			notes = append(notes, fmt.Sprintf("could not start the dev server (%v); run `laman dev start` in the project", err))
		}
	}

	// The new host goes into the hosts file now, while the admin prompt is
	// expected. Without a running laman nothing is touched: the daemon adds
	// the entry on start only when it is elevated.
	hostsHint := false
	if running {
		allNames := sites.Hosts(discover(cfg))
		if slices.Contains(hostsMissingFn(allNames), host) {
			if o.noHosts {
				hostsHint = true
			} else if err := syncHostsFn(allNames, out); err != nil {
				notes = append(notes, fmt.Sprintf("The hosts file was not updated, so %s will not open yet. Run `laman hosts` (asks for admin).", url))
			}
		}
	}

	fmt.Fprintln(out)
	for _, n := range notes {
		fmt.Fprintln(out, "Note: "+n)
	}
	if !running {
		fmt.Fprintln(out, "Start laman (`laman start`) to open it.")
	} else if hostsHint {
		fmt.Fprintln(out, "If the address does not open yet, run `laman hosts` once (asks for admin).")
	}
	if st.name == "wordpress" {
		fmt.Fprintf(out, "Finish the WordPress setup at %s/wp-admin/install.php\n", url)
	}
	fmt.Fprintf(out, "Created %s at %s\n", o.name, url)
	return nil
}

// pickDB settles the database for a starter: the one asked for, else
// MariaDB, else PostgreSQL, else (Laravel only) SQLite.
func pickDB(cfg *config.Config, st *starter, want string) (string, error) {
	have := func(kind string) bool { return config.Active(kind, *pinned(cfg, kind)) != "" }
	usable := func(kind string) bool { return have(kind) && cfg.Enabled(kind) }
	switch want {
	case "":
		switch {
		case usable("mariadb"):
			return "mariadb", nil
		case usable("postgres") && st.laravelish():
			return "postgres", nil
		case st.laravelish():
			return "sqlite", nil
		}
		return "", errors.New("WordPress needs MariaDB; run `laman install mariadb`")
	case "sqlite":
		if !st.laravel() {
			return "", errors.New("WordPress needs MariaDB")
		}
		return want, nil
	case "mariadb", "postgres":
		if want == "postgres" && !st.laravelish() {
			return "", errors.New("WordPress needs MariaDB")
		}
		if !have(want) {
			return "", fmt.Errorf("%s is not installed; run `laman install %s`", serverTitle(want), want)
		}
		if !cfg.Enabled(want) {
			return "", fmt.Errorf("%s is turned off; run `laman enable %s`", serverTitle(want), want)
		}
		return want, nil
	}
	return "", fmt.Errorf("unknown database %q; use mariadb, postgres or sqlite", want)
}

// Seams, so tests never reach a database or run the Laravel CLI, go or cargo.
var (
	pickDBFn         = pickDB
	checkDBFreeFn    = checkDBFree
	createDBFn       = createDB
	migrateFn        = migrateGoRust
	laravelMigrateFn = migrateLaravel
	laravelCLINew    = runLaravelCLINew
	laravelCLIFn     = ensureLaravelCLI
	dropEmptyDBFn    = dropEmptyDB
	goRustPrereqs    = goRustTools

	daemonRunningFn = client.Running
	hostsMissingFn  = hosts.Missing
	syncHostsFn     = addHosts
)

func serverTitle(kind string) string { return serviceNames[kind] }

func dbPort(cfg *config.Config, kind string) int {
	if kind == "postgres" {
		return cfg.PostgresPort
	}
	return cfg.MySQLPort
}

// checkDBFree makes sure the server is up and the database does not exist
// yet, before any files are made.
func checkDBFree(cfg *config.Config, kind, name string) error {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(dbPort(cfg, kind)), 2*time.Second)
	if err != nil {
		return fmt.Errorf("%s is not running; start laman (`laman start`) first", serverTitle(kind))
	}
	conn.Close()
	exists, err := dbExists(cfg, kind, name)
	if err != nil {
		return fmt.Errorf("could not ask %s about its databases: %w", serverTitle(kind), err)
	}
	if exists {
		return fmt.Errorf("%s already has a database called %s; pick another project name", serverTitle(kind), name)
	}
	return nil
}

// dbSQL runs one statement on laman's MariaDB or PostgreSQL and returns
// its output. name has been checked to be [a-z0-9_] only.
func dbSQL(cfg *config.Config, kind, sql string) (string, error) {
	return dbSQLOn(cfg, kind, "postgres", sql)
}

// dbSQLOn is dbSQL on a given PostgreSQL database; MariaDB ignores db.
func dbSQLOn(cfg *config.Config, kind, db, sql string) (string, error) {
	var cmd *exec.Cmd
	port := strconv.Itoa(dbPort(cfg, kind))
	if kind == "postgres" {
		psql := install.PostgresBin(config.Active("postgres", cfg.Postgres), "psql")
		cmd = exec.Command(psql, "-h", "127.0.0.1", "-p", port, "-U", "postgres", "-d", db, "-tAc", sql)
	} else {
		cli := install.MariaDBBin(install.MariaDBInstallDir(config.Active("mariadb", cfg.MariaDB)), "mariadb", "mysql")
		if cli == "" {
			return "", errors.New("the MariaDB client is missing")
		}
		cmd = exec.Command(cli, "-h", "127.0.0.1", "-P", port, "-u", "root", "-N", "-B", "-e", sql)
	}
	noConsole(cmd)
	// Only stdout is the answer: MariaDB's client warns about TLS on stderr.
	var stderr strings.Builder
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(b)), nil
}

func dbExists(cfg *config.Config, kind, name string) (bool, error) {
	q := "SELECT 1 FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = '" + name + "'"
	if kind == "postgres" {
		q = "SELECT 1 FROM pg_database WHERE datname = '" + name + "'"
	}
	out, err := dbSQL(cfg, kind, q)
	return out != "", err
}

func createDB(cfg *config.Config, kind, name string) error {
	q := "CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
	if kind == "postgres" {
		q = `CREATE DATABASE "` + name + `"`
	}
	_, err := dbSQL(cfg, kind, q)
	return err
}

// dropEmptyDB drops a database laman made for a project that failed, but
// only while it has no tables: once the installer has migrated, it stays
// and dropped is false.
func dropEmptyDB(cfg *config.Config, kind, name string) (dropped bool, err error) {
	var count string
	if kind == "postgres" {
		count, err = dbSQLOn(cfg, kind, name, "SELECT COUNT(*) FROM pg_tables WHERE schemaname='public'")
	} else {
		count, err = dbSQL(cfg, kind, "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA='"+name+"'")
	}
	if err != nil {
		return false, err
	}
	if count != "0" {
		return false, nil
	}
	q := "DROP DATABASE `" + name + "`"
	if kind == "postgres" {
		q = `DROP DATABASE "` + name + `"`
	}
	if _, err = dbSQL(cfg, kind, q); err != nil {
		return false, err
	}
	return true, nil
}

// setupLaravel points a fresh Laravel app at laman: its address, mail to
// Mailpit, Redis's port, and the database, which cmdNew made before the
// installer ran. The installer has already made .env and the app key.
func setupLaravel(cfg *config.Config, r *runner, dir, url, db, name string) []string {
	var notes []string
	env := filepath.Join(dir, ".env")
	values := map[string]string{
		"APP_URL":     url,
		"MAIL_MAILER": "smtp",
		"MAIL_HOST":   "127.0.0.1",
		"MAIL_PORT":   strconv.Itoa(cfg.SMTPPort),
		"REDIS_HOST":  "127.0.0.1",
		"REDIS_PORT":  strconv.Itoa(cfg.RedisPort),
	}
	if db != "sqlite" {
		values["DB_CONNECTION"] = map[string]string{"mariadb": "mariadb", "postgres": "pgsql"}[db]
		values["DB_HOST"] = "127.0.0.1"
		values["DB_PORT"] = strconv.Itoa(dbPort(cfg, db))
		values["DB_DATABASE"] = name
		values["DB_USERNAME"] = map[string]string{"mariadb": "root", "postgres": "postgres"}[db]
		values["DB_PASSWORD"] = ""
	}
	if err := install.SetEnv(env, values); err != nil {
		return append(notes, fmt.Sprintf("could not update .env: %v", err))
	}
	if db != "sqlite" {
		if err := laravelMigrateFn(r, dir); err != nil {
			notes = append(notes, "the migrations failed; run `laman php artisan migrate` in the project")
		} else {
			os.Remove(filepath.Join(dir, "database", "database.sqlite"))
		}
	}
	return notes
}

// setupLaravelGoRust points a fresh Laravel for Go or Rust app at laman's
// PostgreSQL, address and Redis, then migrates. The starter's own .env
// (made by the CLI) keeps everything else, including MAIL_MAILER=log:
// neither framework has an SMTP mailer.
func setupLaravelGoRust(cfg *config.Config, r *runner, dir, url, lang, name string) []string {
	if err := createDBFn(cfg, "postgres", name); err != nil {
		return []string{fmt.Sprintf("could not create the PostgreSQL database %s (%v); create it and set DATABASE_URL in .env", name, err)}
	}
	fmt.Fprintf(r.out, "Created the PostgreSQL database %s\n", name)
	values := map[string]string{
		"DATABASE_URL": fmt.Sprintf("postgres://postgres@127.0.0.1:%d/%s", cfg.PostgresPort, name),
		"APP_URL":      url,
		"REDIS_URL":    fmt.Sprintf("redis://127.0.0.1:%d", cfg.RedisPort),
	}
	if err := install.SetEnv(filepath.Join(dir, ".env"), values); err != nil {
		return []string{fmt.Sprintf("could not update .env: %v", err)}
	}
	if err := migrateFn(r, dir, lang); err != nil {
		exe, args := migrateCmd(lang)
		return []string{fmt.Sprintf("the migrations failed; run `%s %s` in the project", exe, strings.Join(args, " "))}
	}
	return nil
}

// migrateCmd is the command that migrates a Go or Rust Laravel app.
func migrateCmd(lang string) (string, []string) {
	if lang == "rust" {
		return "cargo", []string{"run", "--quiet", "--", "migrate"}
	}
	return "go", []string{"run", ".", "migrate"}
}

func migrateLaravel(r *runner, dir string) error {
	return r.php(dir, "artisan", "migrate", "--force", "--no-interaction")
}

func migrateGoRust(r *runner, dir, lang string) error {
	exe, args := migrateCmd(lang)
	return r.run(dir, r.lookup(exe), args...)
}

// runLaravelCLINew makes the project with the Laravel CLI; args come after
// the exe. Its stdin answers "no" to an offer to update itself.
func runLaravelCLINew(r *runner, parent string, args []string) error {
	exe := install.LaravelCLIExe()
	if exe == "" {
		return errors.New("the Laravel CLI is not installed; run `laman install laravel`")
	}
	r.stdin = strings.NewReader("n\n")
	defer func() { r.stdin = nil }()
	return r.run(parent, exe, args...)
}

// ensureLaravelCLI returns the Laravel CLI, installing it when it is missing.
func ensureLaravelCLI() (string, error) {
	if exe := install.LaravelCLIExe(); exe != "" {
		return exe, nil
	}
	if _, err := install.LaravelCLI(); err != nil {
		return "", err
	}
	if exe := install.LaravelCLIExe(); exe != "" {
		return exe, nil
	}
	return "", errors.New("the Laravel CLI is missing after installing it")
}

// composerShim gives the Laravel installer a `composer` command: laman has
// only composer.phar, which it fetches when it is missing. It returns the
// folder to put on PATH.
func composerShim(phpExe string) (string, error) {
	phar, err := composerPhar()
	if err != nil {
		return "", err
	}
	return writeComposerShim(phpExe, phar)
}

// writeComposerShim writes composer.bat, which runs phar with phpExe, into
// a folder for that PHP version and returns the folder. It is written on
// every run, in case Composer was updated; one folder per PHP keeps two
// runs with different PHPs from overwriting each other's shim.
func writeComposerShim(phpExe, phar string) (string, error) {
	// Not under bin/composer, where folders are Composer versions.
	dir := filepath.Join(config.BinDir("composer-shim"), filepath.Base(filepath.Dir(phpExe)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	bat := `@"` + phpExe + `" "` + phar + `" %*` + "\r\n"
	return dir, os.WriteFile(filepath.Join(dir, "composer.bat"), []byte(bat), 0o644)
}

// goRustTools checks what Laravel for Go or Rust needs and installs the
// Laravel CLI when it is missing. It returns Node's folder, the CLI and the
// toolchain folders that go on PATH.
func goRustTools(cfg *config.Config, lang string) (nodeDir, cliExe string, extra []string, err error) {
	if nodeDir = install.NodeDir(cfg.DefaultNode()); nodeDir == "" {
		return "", "", nil, errors.New("this starter needs Node; run `laman install node`")
	}
	if lang == "go" {
		if _, v := install.FindGo(); v == "" || !install.VersionAtLeast(v, "1.27") {
			return "", "", nil, errors.New("Laravel for Go needs Go 1.27 or newer; run `laman install go`")
		}
		if bin := install.GoBin(); bin != "" {
			extra = append(extra, bin)
		}
	} else {
		if v := install.RustVersion(); v == "" || !install.VersionAtLeast(v, "1.99") {
			return "", "", nil, errors.New("Laravel for Rust needs Rust 1.99 or newer; run `laman install rust`")
		}
		if !install.HaveBuildTools() {
			return "", "", nil, errors.New("Laravel for Rust needs the C++ build tools; run `laman install rust`")
		}
		if bin := install.CargoBin(); bin != "" {
			extra = append(extra, bin)
		}
	}
	if cliExe, err = ensureLaravelCLI(); err != nil {
		return "", "", nil, err
	}
	return nodeDir, cliExe, extra, nil
}

// setupWordPress makes the database and wp-config.php. The rest is
// WordPress's own five-minute install in the browser.
func setupWordPress(cfg *config.Config, out io.Writer, dir, name string) []string {
	if err := createDB(cfg, "mariadb", name); err != nil {
		return []string{fmt.Sprintf("could not create the database %s (%v); create it, then run the WordPress setup", name, err)}
	}
	fmt.Fprintf(out, "Created the MariaDB database %s\n", name)
	sample, err := os.ReadFile(filepath.Join(dir, "wp-config-sample.php"))
	if err != nil {
		return []string{"wp-config-sample.php is missing; the WordPress setup will ask for the database details (user root, no password, host 127.0.0.1:" + strconv.Itoa(cfg.MySQLPort) + ")"}
	}
	conf := install.WPConfig(string(sample), name, "root", "", "127.0.0.1:"+strconv.Itoa(cfg.MySQLPort), install.Salt)
	if err := os.WriteFile(filepath.Join(dir, "wp-config.php"), []byte(conf), 0o644); err != nil {
		return []string{fmt.Sprintf("could not write wp-config.php: %v", err)}
	}
	return nil
}

func writePlainPHP(dir, name string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	page := `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + name + `</title>
<body style="font: 16px/1.5 system-ui, sans-serif; max-width: 40rem; margin: 4rem auto; padding: 0 1rem">
<h1>` + name + `</h1>
<p>Running on PHP <?= PHP_VERSION ?>. Edit <code>index.php</code> to get started.</p>
</body>
</html>
`
	return os.WriteFile(filepath.Join(dir, "index.php"), []byte(page), 0o644)
}

// runner runs the tools a starter needs with laman's PHP, Node and npm
// first on PATH, sending their output to out.
type runner struct {
	out    io.Writer
	phpExe string // php.exe
	node   string // Node folder, or ""

	extraPath    []string  // more folders for PATH: Go's bin, cargo's bin, the composer shim
	dropComposer bool      // take Composer's global bin off PATH
	stdin        io.Reader // fed to the next command, if set
}

// lookup finds exe among extraPath, else leaves it to PATH.
func (r *runner) lookup(exe string) string {
	for _, d := range r.extraPath {
		p := filepath.Join(d, exe+".exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return exe
}

func (r *runner) run(dir, exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	var front []string
	if r.phpExe != "" {
		front = append(front, filepath.Dir(r.phpExe))
	}
	if r.node != "" {
		front = append(front, r.node, install.NpmPrefix())
	}
	front = append(front, r.extraPath...)
	appData := ""
	if r.dropComposer {
		appData = os.Getenv("APPDATA")
	}
	cmd.Env = append(os.Environ(), "PATH="+laravelPath(os.Getenv("PATH"), front, appData),
		"COMPOSER_NO_INTERACTION=1", "CI=1", "NO_COLOR=1", "npm_config_yes=true", "npm_config_fund=false", "npm_config_update_notifier=false")
	cmd.Stdout, cmd.Stderr = r.out, r.out
	cmd.Stdin = r.stdin
	noConsole(cmd)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", strings.TrimSuffix(filepath.Base(exe), ".exe"), strings.Join(args, " "), err)
	}
	return nil
}

func (r *runner) php(dir string, args ...string) error { return r.run(dir, r.phpExe, args...) }

// composerPhar returns laman's composer.phar, installing Composer first
// when it is missing.
func composerPhar() (string, error) {
	if phar := install.ComposerPhar(); phar != "" {
		return phar, nil
	}
	if _, err := install.Composer(); err != nil {
		return "", err
	}
	if phar := install.ComposerPhar(); phar != "" {
		return phar, nil
	}
	return "", errors.New("composer.phar is missing after installing Composer")
}

func (r *runner) npm(dir string, args ...string) error {
	cli := filepath.Join(r.node, "node_modules", "npm", "bin", "npm-cli.js")
	return r.run(dir, filepath.Join(r.node, "node.exe"), append([]string{cli}, args...)...)
}

func openNewLog() (*os.File, error) {
	if err := os.MkdirAll(config.LogDir(), 0o755); err != nil {
		return nil, err
	}
	return os.Create(filepath.Join(config.LogDir(), "new.log"))
}

func firstLine(err error) string {
	s, _, _ := strings.Cut(err.Error(), "\n")
	return s
}

// safeName is true for a template or package name with nothing a shell
// or npm could read as an option or a path.
func safeName(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
