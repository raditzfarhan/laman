package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"laman/internal/config"
	"laman/internal/desktop"
	"laman/internal/install"
)

// Node: plain `node`, `npm` and `npx` come from ~/.laman/node, a junction
// to the default version that sits on the user PATH. `laman node|npm|npx`
// additionally honour a project's .nvmrc or .node-version.

// cmdNode runs node, npm or npx with the Node version for the current
// folder.
func cmdNode(tool string, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	v, from, err := nodeHere(cfg)
	if err != nil {
		return err
	}
	isBun := tool == "bun" || tool == "bunx"
	bun := install.BunDir()
	if isBun && bun == "" {
		return errors.New("bun is not installed; run `laman install bun`")
	}
	dir := install.NodeDir(v)
	if dir == "" && !isBun { // bun runs without Node
		if from != "" {
			return fmt.Errorf("%s asks for Node %s, which is not installed; run `laman install node %s`", from, v, v)
		}
		return errors.New("no Node installed; run `laman install node`")
	}
	if cwd, err := os.Getwd(); err == nil && from == "" && dir != "" {
		if msg := config.NodeMismatch(cwd, v); msg != "" {
			fmt.Fprintln(os.Stderr, "laman: "+msg)
		}
	}
	// Child processes (npm scripts, Vite) find the same node and bun first.
	path := os.Getenv("PATH")
	if dir != "" {
		path = dir + ";" + install.NpmPrefix() + ";" + path
	}
	if bun != "" {
		path = bun + ";" + path
	}
	os.Setenv("PATH", path)
	node := filepath.Join(dir, "node.exe")
	switch tool {
	case "bun", "bunx":
		if tool == "bunx" {
			args = append([]string{"x"}, args...)
		}
		return runPassthrough(filepath.Join(bun, "bun.exe"), args...)
	case "npm":
		args = append([]string{filepath.Join(dir, "node_modules", "npm", "bin", "npm-cli.js")}, args...)
	case "npx":
		args = append([]string{filepath.Join(dir, "node_modules", "npm", "bin", "npx-cli.js")}, args...)
	}
	return runPassthrough(node, args...)
}

// nodeHere picks the Node version for the current directory: the nearest
// .nvmrc or .node-version, else the default. from names the file used.
func nodeHere(cfg *config.Config) (version, from string, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return cfg.DefaultNode(), "", nil
	}
	version, from = cfg.NodeFor(cwd)
	return version, from, nil
}

func nodeSpec(s string) string { return config.NodeSpec(s) }

// setDefaultNode makes v the default: config, the ~/.laman/node junction,
// and the PATH entries that expose it.
func setDefaultNode(cfg *config.Config, v string) error {
	dir := install.NodeDir(v)
	if dir == "" {
		return fmt.Errorf("Node %s is not installed", v)
	}
	cfg.Node = v
	if err := cfg.Save(); err != nil {
		return err
	}
	if err := desktop.Junction(config.NodeLink(), dir); err != nil {
		return err
	}
	fmt.Printf("Default Node is now %s (`node`, `npm` and `npx` in new terminals)\n", v)
	return ensureNodePath()
}

// ensureNodePath puts the Node junction and the npm global folder on the
// user PATH, and warns when another Node would be found first.
func ensureNodePath() error {
	added := false
	for _, dir := range []string{config.NodeLink(), install.NpmPrefix()} {
		a, err := addToUserPath(dir)
		if err != nil {
			return fmt.Errorf("add %s to PATH: %w", dir, err)
		}
		added = added || a
	}
	if added {
		fmt.Println("Added laman's Node to your PATH. Open a new terminal to use it.")
	}
	if other := firstNodeOnPath(); other != "" {
		fmt.Printf("Note: %s comes earlier on your PATH, so plain `node` still runs that one.\n"+
			"Remove it (or uninstall that Node/nvm) to let laman manage Node; `laman node` and `laman npm` use laman's either way.\n", other)
	}
	return nil
}

// firstNodeOnPath returns a folder with node.exe that new terminals would
// search before laman's, or "".
func firstNodeOnPath() string {
	link := strings.ToLower(filepath.Clean(config.NodeLink()))
	for _, dir := range savedPathDirs() {
		clean := filepath.Clean(dir)
		if strings.ToLower(clean) == link {
			return ""
		}
		if _, err := os.Stat(filepath.Join(clean, "node.exe")); err == nil {
			return clean
		}
	}
	return ""
}

// ensureGoPath puts laman's Go on the user PATH, and warns when another Go
// would be found first.
func ensureGoPath() error {
	cur := install.GoBin()
	if cur == "" {
		return nil
	}
	if err := desktop.Junction(config.GoLink(), filepath.Dir(cur)); err != nil {
		return err
	}
	bin := filepath.Join(config.GoLink(), "bin")
	added, err := addToUserPath(bin)
	if err != nil {
		return fmt.Errorf("add %s to PATH: %w", bin, err)
	}
	if added {
		fmt.Println("Added laman's Go to your PATH. Open a new terminal to use it.")
	}
	clean := strings.ToLower(filepath.Clean(bin))
	for _, dir := range savedPathDirs() {
		d := filepath.Clean(dir)
		if strings.ToLower(d) == clean {
			break
		}
		if strings.HasPrefix(strings.ToLower(d), strings.ToLower(filepath.Clean(config.BinDir("go")))+`\`) {
			continue // a laman Go folder from an older install is not foreign
		}
		if _, err := os.Stat(filepath.Join(d, "go.exe")); err == nil {
			fmt.Printf("Note: %s comes earlier on your PATH, so plain `go` still runs that one.\n"+
				"Remove it to let laman manage Go.\n", d)
			break
		}
	}
	return nil
}

// cmdLaravel runs the Laravel CLI with laman's Node, Go and cargo first on
// PATH and Composer's global bin folder off it, so the CLI scaffolds and
// serves with laman's tools rather than a stale `laravel` installer.
func cmdLaravel(args []string) error {
	exe := install.LaravelCLIExe()
	if exe == "" {
		return errors.New("the Laravel CLI is not installed; run `laman install laravel`")
	}
	var front []string
	if cfg, err := config.Load(); err == nil {
		v, _, _ := nodeHere(cfg)
		dir := install.NodeDir(v)
		if dir == "" {
			dir = install.NodeDir(cfg.DefaultNode())
		}
		if dir != "" {
			front = append(front, dir, install.NpmPrefix())
		}
	}
	if bin := install.GoBin(); bin != "" {
		front = append(front, bin)
	}
	if bin := install.CargoBin(); bin != "" {
		front = append(front, bin)
	}
	os.Setenv("PATH", laravelPath(os.Getenv("PATH"), front, os.Getenv("APPDATA")))
	return runPassthrough(exe, args...)
}

// laravelPath puts front first on path and drops Composer's global bin
// folder (%APPDATA%\Composer\vendor\bin).
func laravelPath(path string, front []string, appData string) string {
	drop := ""
	if appData != "" {
		drop = strings.ToLower(filepath.Clean(filepath.Join(appData, "Composer", "vendor", "bin")))
	}
	out := append([]string(nil), front...)
	for _, d := range strings.Split(path, ";") {
		if d == "" || (drop != "" && strings.ToLower(filepath.Clean(d)) == drop) {
			continue
		}
		out = append(out, d)
	}
	return strings.Join(out, ";")
}
