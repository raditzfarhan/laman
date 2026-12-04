package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"laman/internal/config"
	"laman/internal/sites"
)

func TestPortArgs(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{
		"dev":"vite --open","serve":"nuxt dev","start":"concurrently \"tsx watch\" \"vite\"","web":"node index.js"}}`), 0o644)
	cases := []struct{ cmd, want string }{
		{"npm run dev", " -- --port 3100 --strictPort"},
		{"pnpm run dev", " --port 3100 --strictPort"},
		{"yarn run serve", " --port 3100"},
		{"npm run start", ""}, // chained: reads $PORT or prints its own address
		{"npm run web", ""},
		{`node_modules\.bin\quasar dev`, " --port 3100"},
		{"node server.js", ""},
	}
	for _, c := range cases {
		if got := portArgs(sites.Site{Path: dir, DevCmd: c.cmd}, 3100); got != c.want {
			t.Errorf("%s: got %q want %q", c.cmd, got, c.want)
		}
	}
}

func TestLocalURL(t *testing.T) {
	for line, want := range map[string]string{
		"  ➜  Local:   http://localhost:5173/":           "5173",
		"  - Local:        http://localhost:3000":        "3000",
		"Listening on http://[::1]:3101":                 "3101",
		"App URL................ http://localhost:9000/": "9000",
		"  ➜  Network: http://192.168.1.4:5173/":         "",
	} {
		m := localURL.FindStringSubmatch(line)
		got := ""
		if m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: got %q want %q", line, got, want)
		}
	}
}

func envValue(env []string, key string) (string, bool) {
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func TestDevEnvGoRust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LAMAN_HOME", home)
	t.Setenv("SERVER_PORT", "1")
	t.Setenv("SERVER_HOST", "inherited")
	goBin := filepath.Join(home, "bin", "go", "1.27.3", "bin")
	os.MkdirAll(goBin, 0o755)
	os.WriteFile(filepath.Join(goBin, "go.exe"), nil, 0o644)
	cargo := t.TempDir()
	os.MkdirAll(filepath.Join(cargo, "bin"), 0o755)
	os.WriteFile(filepath.Join(cargo, "bin", "rustc.exe"), nil, 0o644)
	t.Setenv("CARGO_HOME", cargo)

	env := devEnv(sites.Site{Kind: sites.KindGo, Path: t.TempDir()}, 3123)
	if v, _ := envValue(env, "SERVER_PORT"); v != "3123" {
		t.Errorf("SERVER_PORT = %q", v)
	}
	if v, _ := envValue(env, "SERVER_HOST"); v != "127.0.0.1" {
		t.Errorf("SERVER_HOST = %q", v)
	}
	if v, _ := envValue(env, "PORT"); v != "3123" {
		t.Errorf("PORT = %q", v)
	}
	path, _ := envValue(env, "PATH")
	if !strings.HasPrefix(path, goBin+";") {
		t.Errorf("PATH does not start with Go's bin: %s", path)
	}
	if strings.Contains(path, filepath.Join(cargo, "bin")) {
		t.Errorf("a Go site got cargo on PATH")
	}

	rust := devEnv(sites.Site{Kind: sites.KindRust, Path: t.TempDir()}, 3124)
	path, _ = envValue(rust, "PATH")
	if !strings.HasPrefix(path, filepath.Join(cargo, "bin")+";") {
		t.Errorf("Rust PATH does not start with cargo's bin: %s", path)
	}

	node := devEnv(sites.Site{Kind: sites.KindNode, Path: t.TempDir()}, 3125)
	if v, ok := envValue(node, "SERVER_PORT"); ok {
		t.Errorf("Node site got SERVER_PORT=%s", v)
	}
	if v, _ := envValue(node, "PORT"); v != "3125" {
		t.Errorf("Node PORT = %q", v)
	}
	path, _ = envValue(node, "PATH")
	if strings.Contains(path, goBin) {
		t.Errorf("Node site got Go on PATH")
	}

	// Port 0 (Reverb workers): no port settings at all.
	zero := devEnv(sites.Site{Kind: sites.KindGo, Path: t.TempDir()}, 0)
	for _, k := range []string{"PORT", "SERVER_PORT", "SERVER_HOST"} {
		if v, ok := envValue(zero, k); ok {
			t.Errorf("port 0 left %s=%s", k, v)
		}
	}
	if path, _ := envValue(zero, "PATH"); !strings.HasPrefix(path, goBin+";") {
		t.Errorf("port 0 PATH: %s", path)
	}
}

func TestDevIgnoresPrintedURLForGoRust(t *testing.T) {
	line := "  ➜  Local:   http://localhost:5173/\n"
	for kind, want := range map[string]int{sites.KindGo: 3123, sites.KindRust: 3123, sites.KindNode: 5173} {
		d := &daemon{cfg: config.Default()}
		s := &devServer{site: sites.Site{Kind: kind}, port: 3123}
		out, err := os.Create(filepath.Join(t.TempDir(), "log"))
		if err != nil {
			t.Fatal(err)
		}
		d.readDevOutput(s, strings.NewReader(line), out)
		if s.port != want {
			t.Errorf("%s: port = %d, want %d", kind, s.port, want)
		}
	}
}

func TestDevReadyWait(t *testing.T) {
	for kind, want := range map[string]time.Duration{
		sites.KindRust: 20 * time.Minute, sites.KindGo: 5 * time.Minute, sites.KindNode: 5 * time.Minute,
	} {
		if got := devReadyWait(kind); got != want {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
	if followsPrintedURL(sites.KindGo) || followsPrintedURL(sites.KindRust) || !followsPrintedURL(sites.KindNode) {
		t.Error("followsPrintedURL wrong")
	}
}

// devFixture: a daemon whose Caddy refreshes are switched off (devChanged
// returns early while devRefresh is set), with LAMAN_HOME in a temp dir.
func devFixture(t *testing.T, site sites.Site) *daemon {
	t.Helper()
	t.Setenv("LAMAN_HOME", t.TempDir())
	os.MkdirAll(config.LogDir(), 0o755)
	d := &daemon{cfg: config.Default(), sites: []sites.Site{site}, devRefresh: true}
	t.Cleanup(d.stopAllDev)
	return d
}

func TestStartDevAcceptsGoRust(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755)
	site := sites.Site{Name: "gosite", Host: "gosite.test", Path: dir, Kind: sites.KindGo, DevCmd: "echo hi"}
	d := devFixture(t, site)
	if err := d.startDev("gosite.test"); err != nil {
		t.Errorf("KindGo: %v", err)
	}
	d.stopDev("gosite.test")

	php := sites.Site{Name: "p", Host: "p.test", Path: dir, Kind: sites.KindPHP, DevCmd: "echo hi"}
	d = devFixture(t, php)
	if err := d.startDev("p.test"); err == nil || !strings.Contains(err.Error(), "is not") {
		t.Errorf("KindPHP: %v", err)
	}
}

type procRow struct {
	pid, ppid int
	name      string
}

func processTable(t *testing.T) []procRow {
	t.Helper()
	out, err := exec.Command("powershell.exe", "-NoProfile", "-Command",
		`Get-CimInstance Win32_Process | ForEach-Object { "$($_.ProcessId) $($_.ParentProcessId) $($_.Name)" }`).Output()
	if err != nil {
		t.Fatal(err)
	}
	var rows []procRow
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 3 {
			continue
		}
		p, _ := strconv.Atoi(f[0])
		pp, _ := strconv.Atoi(f[1])
		rows = append(rows, procRow{p, pp, f[2]})
	}
	return rows
}

func TestStopDevEndsGrandchildren(t *testing.T) {
	dir := t.TempDir()
	script := "@echo off\r\necho dev started\r\ncmd /c \"start /b ping -n 61 127.0.0.1 >nul & ping -n 62 127.0.0.1 >nul\"\r\n"
	os.WriteFile(filepath.Join(dir, "dev.cmd"), []byte(script), 0o644)
	site := sites.Site{Name: "gc", Host: "gc.test", Path: dir, Kind: sites.KindGo, DevCmd: `call .\dev.cmd`}
	d := devFixture(t, site)

	var pings []int
	t.Cleanup(func() {
		for _, p := range pings {
			exec.Command("taskkill.exe", "/T", "/F", "/PID", strconv.Itoa(p)).Run()
		}
	})
	if err := d.startDev("gc.test"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	s := d.devs["gc.test"]
	d.mu.Unlock()
	s.mu.Lock()
	root := s.pid
	s.mu.Unlock()
	if root == 0 {
		t.Fatal("no dev pid")
	}
	descends := func(rows []procRow, pid int) bool {
		byPid := map[int]procRow{}
		for _, r := range rows {
			byPid[r.pid] = r
		}
		for i := 0; i < 20; i++ {
			r, ok := byPid[pid]
			if !ok {
				return false
			}
			if r.ppid == root {
				return true
			}
			pid = r.ppid
		}
		return false
	}
	var rows []procRow
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		rows = processTable(t)
		pings = nil
		for _, r := range rows {
			if strings.EqualFold(r.name, "PING.EXE") && descends(rows, r.pid) {
				pings = append(pings, r.pid)
			}
		}
		if len(pings) >= 2 {
			break
		}
	}
	if len(pings) < 2 {
		t.Logf("dev output: %q", s.tail)
		t.Fatalf("expected 2 ping descendants of pid %d, found %v", root, pings)
	}
	if err := d.stopDev("gc.test"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	alive := map[int]bool{}
	for _, r := range processTable(t) {
		alive[r.pid] = strings.EqualFold(r.name, "PING.EXE")
	}
	for _, p := range pings {
		if alive[p] {
			t.Errorf("ping %d survived stopDev", p)
		}
	}
}

func TestStartDevGoNodeModulesCheck(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{}`), 0o644)
	site := sites.Site{Name: "gosite", Host: "gosite.test", Path: dir, Kind: sites.KindGo, DevCmd: "echo hi"}
	d := devFixture(t, site)
	if err := d.startDev("gosite.test"); err == nil || !strings.Contains(err.Error(), "node_modules") {
		t.Errorf("package.json without node_modules: %v", err)
	}

	bare := t.TempDir()
	site = sites.Site{Name: "bare", Host: "bare.test", Path: bare, Kind: sites.KindGo, DevCmd: "echo hi"}
	d = devFixture(t, site)
	if err := d.startDev("bare.test"); err != nil {
		t.Errorf("no package.json: %v", err)
	}
	d.stopDev("bare.test")
}
