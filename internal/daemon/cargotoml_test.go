package daemon

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"laman/internal/config"
	"laman/internal/sites"
)

func TestAddCargoFeature(t *testing.T) {
	const pre = "[package]\nname = \"x\"\n\n[dependencies]\nserde = \"1\"\n"
	const post = "tokio = \"1\"\n\n[profile.dev]\nopt-level = 1\n"
	cases := []struct{ name, in, want string }{
		{"string version",
			"laravel-rust = \"0.1\"\n",
			"laravel-rust = { version = \"0.1\", features = [\"reverb\"] }\n"},
		{"existing features",
			"laravel-rust = { version = \"0.1\", features = [\"database-postgres\", \"redis\", \"sqs\"] }\n",
			"laravel-rust = { version = \"0.1\", features = [\"database-postgres\", \"redis\", \"sqs\", \"reverb\"] }\n"},
		{"inline without features",
			"laravel-rust = { version = \"0.1\", default-features = false }\n",
			"laravel-rust = { version = \"0.1\", default-features = false, features = [\"reverb\"] }\n"},
		{"table with features",
			"[dependencies.laravel-rust]\nversion = \"0.1\"\nfeatures = [\"redis\"]\n",
			"[dependencies.laravel-rust]\nversion = \"0.1\"\nfeatures = [\"redis\", \"reverb\"]\n"},
		{"table without features",
			"[dependencies.laravel-rust]\nversion = \"0.1\"\n\n[other]\na = 1\n",
			"[dependencies.laravel-rust]\nversion = \"0.1\"\nfeatures = [\"reverb\"]\n\n[other]\na = 1\n"},
		{"already present",
			"laravel-rust = { version = \"0.1\", features = [\"reverb\"] }\n",
			"laravel-rust = { version = \"0.1\", features = [\"reverb\"] }\n"},
		{"comment kept",
			"laravel-rust = { version = \"0.1\", features = [\"redis\"] } # keep\n",
			"laravel-rust = { version = \"0.1\", features = [\"redis\", \"reverb\"] } # keep\n"},
		{"crlf kept",
			"laravel-rust = { version = \"0.1\", features = [\"redis\"] }\r\ntokio = \"1\"\r\n",
			"laravel-rust = { version = \"0.1\", features = [\"redis\", \"reverb\"] }\r\ntokio = \"1\"\r\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := pre + c.in + post
			if strings.Contains(c.in, "\r\n") {
				in = strings.ReplaceAll(pre, "\n", "\r\n") + c.in + strings.ReplaceAll(post, "\n", "\r\n")
			}
			want := strings.Replace(in, c.in, c.want, 1)
			got, changed, err := addCargoFeature(in, "laravel-rust", "reverb")
			if err != nil || got != want {
				t.Errorf("got %q, %v\nwant %q", got, err, want)
			}
			if changed != (c.in != c.want) {
				t.Errorf("changed = %v", changed)
			}
			if !hasCargoFeature(got, "laravel-rust", "reverb") {
				t.Errorf("result lacks the feature")
			}
		})
	}
}

func TestAddCargoFeatureMultiline(t *testing.T) {
	in := "[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\n  \"redis\",\n] }\n"
	got, changed, err := addCargoFeature(in, "laravel-rust", "reverb")
	if err == nil || !strings.Contains(err.Error(), `add "reverb" to laravel-rust's features in Cargo.toml by hand`) || changed || got != in {
		t.Errorf("got %q %v %v", got, changed, err)
	}
}

func TestHasCargoFeature(t *testing.T) {
	cases := []struct {
		toml string
		want bool
	}{
		{"[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\"redis\", \"reverb\"] }\n", true},
		{"[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\"redis\"] }\n", false},
		{"[dependencies]\nlaravel-rust = \"0.1\"\n", false},
		{"[dependencies.laravel-rust]\nversion = \"0.1\"\nfeatures = [\"reverb\"]\n", true},
		{"[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\n \"reverb\",\n] }\n", true},
		{"[dev-dependencies]\nlaravel-rust = { features = [\"reverb\"] }\n", false},
		{"[dependencies]\nother = { features = [\"reverb\"] }\n", false},
		{"", false},
	}
	for i, c := range cases {
		if got := hasCargoFeature(c.toml, "laravel-rust", "reverb"); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}

func TestCargoFeatureRoute(t *testing.T) {
	const old = "[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\"redis\"] }\n"
	d, s := goSiteDaemon(t, sites.KindRust, "")
	path := filepath.Join(s.Path, "Cargo.toml")
	os.WriteFile(path, []byte(old), 0o644)
	mux := http.NewServeMux()
	d.workerRoutes(mux)

	rec := call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":true`) {
		t.Fatalf("route: %d %s", rec.Code, rec.Body)
	}
	b, _ := os.ReadFile(path)
	if !hasCargoFeature(string(b), "laravel-rust", "reverb") {
		t.Errorf("Cargo.toml = %q", b)
	}
	ents, _ := os.ReadDir(filepath.Join(config.DataDir(), "cargo-backups", "shop"))
	if len(ents) != 1 || !strings.HasSuffix(ents[0].Name(), ".toml") {
		t.Fatalf("backups = %v", ents)
	}
	if bk, _ := os.ReadFile(filepath.Join(config.DataDir(), "cargo-backups", "shop", ents[0].Name())); string(bk) != old {
		t.Errorf("backup = %q", bk)
	}
	if !strings.Contains(rec.Body.String(), strings.TrimSuffix(ents[0].Name(), ".toml")) {
		t.Errorf("reply lacks backup id: %s", rec.Body)
	}
	rec = call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":false`) {
		t.Errorf("again: %d %s", rec.Code, rec.Body)
	}
}

func TestCargoFeatureRouteRefusals(t *testing.T) {
	d, _ := goSiteDaemon(t, sites.KindGo, "")
	mux := http.NewServeMux()
	d.workerRoutes(mux)
	if rec := call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("go site: %d %s", rec.Code, rec.Body)
	}

	d, s := goSiteDaemon(t, sites.KindRust, "")
	os.WriteFile(filepath.Join(s.Path, "Cargo.toml"), []byte("[dependencies]\nlaravel-rust = { version = \"0.1\", features = [\n\"a\"] }\n"), 0o644)
	mux = http.NewServeMux()
	d.workerRoutes(mux)
	if rec := call(mux, "POST", "/api/reverb/cargo-feature", `{"site":"shop.test"}`); rec.Code != http.StatusConflict {
		t.Errorf("multi-line: %d %s", rec.Code, rec.Body)
	}
}
