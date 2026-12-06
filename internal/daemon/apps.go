package daemon

import (
	"net/http"
	"sync"
	"time"

	"laman/internal/config"
	"laman/internal/install"
)

// Apps from the dashboard. Installs, updates and removals run the
// `laman app` CLI as the background job, so they behave exactly like the
// terminal; the CLI tells this daemon to start serving the result.

type appInfo struct {
	*install.AppSpec
	Installed string `json:"installed,omitempty"` // version, "" when not installed
	Latest    string `json:"latest,omitempty"`    // newest on offer, when known
	Default   bool   `json:"default,omitempty"`   // behind db.<tld>
}

// appLatest caches each app's newest version for an hour, fetched in the
// background so the page never waits on GitHub. check() fetches at once,
// for the dashboard's "Check for updates".
type appLatest struct {
	mu       sync.Mutex
	versions map[string]string
	at       time.Time
	fetching bool
	lookup   func(*install.AppSpec) (string, error) // nil: install.LatestApp
}

func (a *appLatest) get() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.fetching && time.Since(a.at) > time.Hour {
		a.fetching = true
		go func() {
			a.fetch()
			a.mu.Lock()
			a.fetching = false
			a.mu.Unlock()
		}()
	}
	return a.copyLocked()
}

// check looks every app up now and returns the versions and the apps whose
// lookup failed.
func (a *appLatest) check() (map[string]string, []string) {
	failed := a.fetch()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.copyLocked(), failed
}

// fetch looks every app up. An app whose lookup fails keeps the version
// known before, so a GitHub hiccup doesn't hide an update.
func (a *appLatest) fetch() (failed []string) {
	lookup := a.lookup
	if lookup == nil {
		lookup = install.LatestApp
	}
	found := map[string]string{}
	for _, spec := range install.AppCatalog {
		if v, err := lookup(spec); err == nil && v != "" {
			found[spec.Name] = v
		} else {
			failed = append(failed, spec.Title)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range a.versions {
		if _, ok := found[k]; !ok {
			found[k] = v
		}
	}
	a.versions, a.at = found, time.Now()
	return failed
}

func (a *appLatest) copyLocked() map[string]string {
	out := map[string]string{}
	for k, v := range a.versions {
		out[k] = v
	}
	return out
}

func appArg(r *http.Request) (*install.AppSpec, bool) {
	var req struct{ Name string }
	if err := readJSON(r, &req); err != nil {
		return nil, false
	}
	spec := install.AppByName(req.Name)
	return spec, spec != nil
}

func (d *daemon) appRoutes(mux *http.ServeMux) {
	list := func(w http.ResponseWriter, latest map[string]string, failed []string) {
		cfg, err := config.Load()
		if err != nil {
			fail(w, http.StatusInternalServerError, "%v", err)
			return
		}
		var list []appInfo
		for _, spec := range install.AppCatalog {
			list = append(list, appInfo{AppSpec: spec, Installed: cfg.Apps[spec.Name], Latest: latest[spec.Name],
				Default: cfg.DefaultDBClient() == spec.Name})
		}
		writeJSON(w, struct {
			Apps   []appInfo `json:"apps"`
			TLD    string    `json:"tld"`
			Job    jobState  `json:"job"`
			Failed []string  `json:"failed,omitempty"` // apps a check couldn't look up
		}{list, cfg.TLD, d.installJob.state(), failed})
	}
	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		list(w, d.appLatest.get(), nil)
	})
	mux.HandleFunc("POST /api/apps/check", func(w http.ResponseWriter, r *http.Request) {
		latest, failed := d.appLatest.check()
		list(w, latest, failed)
	})
	job := func(verb string, args func(name string) []string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			spec, ok := appArg(r)
			if !ok {
				fail(w, http.StatusBadRequest, "bad request")
				return
			}
			if err := d.runJob(verb+" "+spec.Title, args(spec.Name), nil); err != nil {
				fail(w, http.StatusConflict, "%v", err)
				return
			}
			writeJSON(w, d.installJob.state())
		}
	}
	mux.HandleFunc("POST /api/apps/install", job("Installing", func(n string) []string { return []string{"app", "install", n} }))
	mux.HandleFunc("POST /api/apps/update", job("Updating", func(n string) []string { return []string{"app", "update", n} }))
	mux.HandleFunc("POST /api/apps/remove", job("Removing", func(n string) []string { return []string{"app", "remove", n, "--yes"} }))
	// The CLI holds an app's workers stopped around an update's folder swap
	// or a removal, then releases them.
	mux.HandleFunc("POST /api/apps/workers", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Name, Action string }
		spec := (*install.AppSpec)(nil)
		if readJSON(r, &req) == nil {
			spec = install.AppByName(req.Name)
		}
		if spec == nil || (req.Action != "stop" && req.Action != "start") {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		if req.Action == "stop" {
			if !d.stopAppWorkers(spec.Name, true) {
				fail(w, http.StatusConflict, "%s's workers are still stopping", spec.Title)
				return
			}
		} else if err := d.releaseAppWorkers(spec.Name); err != nil {
			fail(w, http.StatusInternalServerError, "%v", err)
			return
		}
		writeJSON(w, struct{}{})
	})
	mux.HandleFunc("POST /api/apps/default", func(w http.ResponseWriter, r *http.Request) {
		spec, ok := appArg(r)
		if !ok || spec.Category != "database" {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		d.installJob.clear()
		err := d.changeConfig(func(c *config.Config) error {
			if _, ok := c.Apps[spec.Name]; ok {
				c.DBClient = spec.Name
			}
			return nil
		})
		if err != nil {
			fail(w, http.StatusBadRequest, "%v", err)
			return
		}
		writeJSON(w, struct{ OK bool }{true})
	})
}
