package daemon

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"laman/internal/config"
)

// The dashboard's "New project" runs `laman new` as the background job,
// so it does exactly what the command does.

var (
	newName    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	newStarter = map[string]bool{"laravel": true, "laravel-go": true, "laravel-rust": true,
		"wordpress": true, "php": true, "vite": true}
	newDB    = map[string]bool{"": true, "mariadb": true, "postgres": true, "sqlite": true}
	newKit   = map[string]bool{"": true, "react": true, "vue": true, "svelte": true, "livewire": true}
	newAuth  = map[string]bool{"": true, "laravel": true, "workos": true, "none": true}
	newTests = map[string]bool{"": true, "pest": true, "phpunit": true}
	newBoost = map[string]bool{"": true, "yes": true, "no": true}
	newUsing = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*$`)
)

// newReq is the dashboard's "New project" form. The Laravel fields only
// apply to the laravel starter; for other starters they are ignored.
type newReq struct {
	Name, Starter, DB, PHP, Folder, Kit, Auth, Using, Tests, Boost string
	Teams, LivewireClass                                           bool
}

// newArgs turns a dashboard request into `laman new` arguments, refusing
// anything the form could not have sent.
func newArgs(cfg *config.Config, q newReq) ([]string, bool) {
	if !newName.MatchString(q.Name) || len(q.Name) > 50 || !newStarter[q.Starter] || !newDB[q.DB] || !safeArg(q.PHP) {
		return nil, false
	}
	args := []string{"new", q.Name, q.Starter}
	goRust := q.Starter == "laravel-go" || q.Starter == "laravel-rust" // always PostgreSQL, no PHP
	if q.DB != "" && !goRust {
		args = append(args, "--db", q.DB)
	}
	if q.PHP != "" && !goRust {
		args = append(args, "--php", q.PHP)
	}
	if q.Starter == "laravel" {
		if !newKit[q.Kit] || !newAuth[q.Auth] || !newTests[q.Tests] || !newBoost[q.Boost] ||
			(q.Using != "" && !newUsing.MatchString(q.Using)) {
			return nil, false
		}
		if q.Kit != "" && q.Using != "" {
			return nil, false // a starter kit and a custom starter are exclusive
		}
		if q.Auth == "none" {
			q.Teams = false
		}
		// laman new refuses --auth and --teams without a kit, and
		// --livewire-class-components without livewire: drop stale ones.
		if q.Kit == "" {
			q.Auth, q.Teams = "", false
		}
		if q.Kit != "livewire" {
			q.LivewireClass = false
		}
		if q.Kit != "" {
			args = append(args, "--kit", q.Kit)
		}
		if q.Using != "" {
			args = append(args, "--using", q.Using)
		}
		if q.Auth != "" {
			args = append(args, "--auth", q.Auth)
		}
		if q.Teams {
			args = append(args, "--teams")
		}
		if q.LivewireClass {
			args = append(args, "--livewire-class-components")
		}
		if q.Tests != "" {
			args = append(args, "--tests", q.Tests)
		}
		switch q.Boost {
		case "yes":
			args = append(args, "--boost")
		case "no":
			args = append(args, "--no-boost")
		}
	}
	if q.Folder != "" {
		found := false
		for _, d := range cfg.SitesDirs() {
			if strings.EqualFold(filepath.Clean(d), filepath.Clean(q.Folder)) {
				found = true
			}
		}
		if !found {
			return nil, false
		}
		args = append(args, "--in", q.Folder)
	}
	return args, true
}

func (d *daemon) newProjectRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/new", func(w http.ResponseWriter, r *http.Request) {
		var req newReq
		if err := readJSON(r, &req); err != nil {
			fail(w, http.StatusBadRequest, "bad request: %v", err)
			return
		}
		cfg, err := config.Load()
		if err != nil {
			fail(w, http.StatusInternalServerError, "%v", err)
			return
		}
		args, ok := newArgs(cfg, req)
		if !ok {
			fail(w, http.StatusBadRequest, "use lowercase letters, digits and dashes for the name, pick a starter, and valid Laravel choices")
			return
		}
		if err := d.runJob("Creating "+req.Name, args, func() { d.refresh() }); err != nil {
			fail(w, http.StatusConflict, "%v", err)
			return
		}
		writeJSON(w, d.installJob.state())
	})
}
