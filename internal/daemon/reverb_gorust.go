package daemon

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"laman/internal/install"
	"laman/internal/sites"
)

// Reverb for Laravel Go and Rust sites: the app's own binary serves it
// (`go run . reverb:start`, `cargo run -- reverb:start`), so there is no PHP
// and no artisan. The queue worker stays PHP-only.

// rustHasReverb reports whether a Rust app was built with Reverb support.
// It reads the project's Cargo.toml.
var rustHasReverb = func(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	return err == nil && hasCargoFeature(string(b), "laravel-rust", "reverb")
}

// laravelApp: a project laman can run workers for: it has artisan, or is a
// Laravel Go or Rust app.
func laravelApp(s sites.Site) bool {
	return s.Kind == sites.KindGo || s.Kind == sites.KindRust || exists(filepath.Join(s.Path, "artisan"))
}

// goRustKind: the sites whose Reverb runs from the app's own binary.
func goRustKind(kind string) bool { return kind == sites.KindGo || kind == sites.KindRust }

// reverbCommand: the program, arguments and extra environment that start
// Reverb on port for a Go or Rust site.
func reverbCommand(site sites.Site, port int) (exe string, args []string, env []string) {
	env = []string{"REVERB_SERVER_HOST=127.0.0.1", "REVERB_SERVER_PORT=" + strconv.Itoa(port)}
	if site.Kind == sites.KindRust {
		exe = "cargo"
		if bin := install.CargoBin(); bin != "" {
			exe = filepath.Join(bin, "cargo.exe")
		}
		return exe, []string{"run", "--quiet", "--", "reverb:start"}, env
	}
	exe = "go"
	if bin := install.GoBin(); bin != "" {
		exe = filepath.Join(bin, "go.exe")
	}
	return exe, []string{"run", ".", "reverb:start"}, env
}

// reverbReadyWait: how long Reverb has to open its port; a Go or Rust app
// may have to compile first.
func reverbReadyWait(kind string) time.Duration {
	if goRustKind(kind) {
		return devReadyWait(kind)
	}
	return workerReadyWait
}

// randomString returns n characters drawn from alphabet, from crypto/rand.
func randomString(alphabet string, n int) string {
	var b strings.Builder
	for range n {
		i, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err) // crypto/rand does not fail on supported systems
		}
		b.WriteByte(alphabet[i.Int64()])
	}
	return b.String()
}

// reverbCredentials: the REVERB_APP_* values of vals that are empty or
// missing, filled with random ones (id 6 digits, key and secret 20 lowercase
// alphanumerics).
func reverbCredentials(vals map[string]string) []envKV {
	const alnum = "abcdefghijklmnopqrstuvwxyz0123456789"
	var out []envKV
	if vals["REVERB_APP_ID"] == "" {
		out = append(out, envKV{"REVERB_APP_ID", randomString("0123456789", 6)})
	}
	if vals["REVERB_APP_KEY"] == "" {
		out = append(out, envKV{"REVERB_APP_KEY", randomString(alnum, 20)})
	}
	if vals["REVERB_APP_SECRET"] == "" {
		out = append(out, envKV{"REVERB_APP_SECRET", randomString(alnum, 20)})
	}
	return out
}

// queueRunsWithDev: the package.json "dev" script starts a queue worker too.
func queueRunsWithDev(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	return json.Unmarshal(b, &pkg) == nil && strings.Contains(pkg.Scripts["dev"], "queue")
}
