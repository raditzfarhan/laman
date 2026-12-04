package daemon

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"laman/internal/config"
	"laman/internal/sites"
)

func TestAddCargoFeatureRefusesUnknownForms(t *testing.T) {
	for name, in := range map[string]string{
		"absent":     "[dependencies]\nserde = \"1\"\n",
		"dotted key": "[dependencies]\nlaravel-rust.version = \"1\"\n",
		"quoted key": "[dependencies]\n\"laravel-rust\" = \"1\"\n",
		"dev only":   "[dev-dependencies]\nlaravel-rust = \"1\"\n",
		"workspace":  "[workspace.dependencies]\nlaravel-rust = \"1\"\n",
		"target":     "[target.'cfg(unix)'.dependencies]\nlaravel-rust = \"1\"\n",
	} {
		got, changed, err := addCargoFeature(in, "laravel-rust", "reverb")
		if !errors.Is(err, errCargoByHand) || changed || got != in ||
			!strings.Contains(err.Error(), `add "reverb" to laravel-rust's features in Cargo.toml by hand`) {
			t.Errorf("%s: %q %v %v", name, got, changed, err)
		}
	}
}

func TestHasCargoFeatureNotFooled(t *testing.T) {
	for _, in := range []string{
		"[dependencies]\nlaravel-rust = { version = \"1\", features = [\"reverb-tls\"] }\n",
		"[dependencies]\nlaravel-rust = { version = \"1\", features = [\"redis\"] } # \"reverb\"\n",
		"[dependencies.laravel-rust]\nfeatures = [\"redis\"] # \"reverb\"\n",
	} {
		if hasCargoFeature(in, "laravel-rust", "reverb") {
			t.Errorf("counted as present: %q", in)
		}
	}
}

func TestCargoFeatureRouteConflicts(t *testing.T) {
	d, s := goSiteDaemon(t, sites.KindRust, "")
	mux := http.NewServeMux()
	d.workerRoutes(mux)
	rec := call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "this app has no Cargo.toml") {
		t.Errorf("no file: %d %s", rec.Code, rec.Body)
	}
	const in = "[dependencies]\nlaravel-rust.version = \"1\"\n"
	path := filepath.Join(s.Path, "Cargo.toml")
	os.WriteFile(path, []byte(in), 0o644)
	rec = call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "by hand") {
		t.Errorf("dotted key: %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(path); string(b) != in {
		t.Errorf("file changed: %q", b)
	}
	if exists(filepath.Join(config.DataDir(), "cargo-backups", "shop")) {
		t.Errorf("backup written")
	}
}
