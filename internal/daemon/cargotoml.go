package daemon

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"laman/internal/config"
	"laman/internal/sites"
)

// Editing a Rust app's Cargo.toml to turn on a crate feature. There is no
// TOML library: the edit is line based, inside [dependencies] only, and
// touches no other line.

var (
	cargoHeaderRe   = regexp.MustCompile(`^\s*\[([^\[\]]+)\]\s*(#.*)?$`)
	cargoFeaturesRe = regexp.MustCompile(`^(\s*features\s*=\s*)\[`)
	cargoVersionRe  = regexp.MustCompile(`^\s*version\s*=`)
)

// cargoManual is the error for a features array the line editor can't take.
func cargoManual(feature, crate string) error {
	return cargoByHand{fmt.Sprintf("add %q to %s's features in Cargo.toml by hand", feature, crate)}
}

// errCargoByHand marks a Cargo.toml laman can't edit safely.
var errCargoByHand = errors.New("edit Cargo.toml by hand")

type cargoByHand struct{ msg string }

func (e cargoByHand) Error() string        { return e.msg }
func (e cargoByHand) Is(target error) bool { return target == errCargoByHand }

var errNoCargo = errors.New("this app has no Cargo.toml")

// cargoSplitComment splits a line at a # outside quotes.
func cargoSplitComment(s string) (code, comment string) {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// cargoQuoted reports whether the array text has feature as a string item.
func cargoQuoted(arr, feature string) bool {
	return strings.Contains(arr, `"`+feature+`"`) || strings.Contains(arr, `'`+feature+`'`)
}

// cargoLine is one line of the file without its line ending.
type cargoLine struct{ text, eol string }

func cargoLines(toml string) []cargoLine {
	parts := strings.SplitAfter(toml, "\n")
	out := make([]cargoLine, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		l := cargoLine{text: p}
		if strings.HasSuffix(l.text, "\n") {
			l.text, l.eol = l.text[:len(l.text)-1], "\n"
		}
		if strings.HasSuffix(l.text, "\r") {
			l.text, l.eol = l.text[:len(l.text)-1], "\r"+l.eol
		}
		out = append(out, l)
	}
	return out
}

func cargoJoin(lines []cargoLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return b.String()
}

// cargoTarget finds where crate's dependency is declared: an inline line
// in [dependencies] (inline >= 0), or a [dependencies.<crate>] table
// (table: header line index, with its version and features lines).
type cargoTarget struct {
	inline                       int
	header, version, featuresIdx int
}

func cargoFind(lines []cargoLine, crate string) cargoTarget {
	t := cargoTarget{inline: -1, header: -1, version: -1, featuresIdx: -1}
	keyRe := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(crate) + `\s*=`)
	section := ""
	for i, l := range lines {
		if m := cargoHeaderRe.FindStringSubmatch(l.text); m != nil && !strings.HasPrefix(strings.TrimSpace(l.text), "[[") {
			section = strings.Join(strings.Fields(m[1]), "")
			if section == "dependencies."+crate && t.header < 0 {
				t.header = i
			}
			continue
		}
		switch {
		case section == "dependencies" && t.inline < 0 && keyRe.MatchString(l.text):
			t.inline = i
		case section == "dependencies."+crate && t.header >= 0:
			if cargoVersionRe.MatchString(l.text) && t.version < 0 {
				t.version = i
			}
			if cargoFeaturesRe.MatchString(l.text) && t.featuresIdx < 0 {
				t.featuresIdx = i
			}
		}
	}
	return t
}

// cargoArray returns the text of the features array starting on lines[i]
// (the "[" onward), following it over lines until its "]".
func cargoArray(lines []cargoLine, i int, re *regexp.Regexp) (string, bool) {
	code, _ := cargoSplitComment(lines[i].text)
	loc := re.FindStringIndex(code)
	if loc == nil {
		return "", false
	}
	text := code[loc[1]-1:]
	for j := i; ; {
		if k := strings.Index(text, "]"); k >= 0 {
			return text[:k+1], true
		}
		j++
		if j >= len(lines) {
			return text, false
		}
		more, _ := cargoSplitComment(lines[j].text)
		text += "\n" + more
	}
}

var cargoInlineFeaturesRe = regexp.MustCompile(`features\s*=\s*\[`)

// hasCargoFeature reports whether crate's declared features include feature.
func hasCargoFeature(toml, crate, feature string) bool {
	lines := cargoLines(toml)
	t := cargoFind(lines, crate)
	switch {
	case t.inline >= 0:
		arr, _ := cargoArray(lines, t.inline, cargoInlineFeaturesRe)
		return cargoQuoted(arr, feature)
	case t.featuresIdx >= 0:
		arr, _ := cargoArray(lines, t.featuresIdx, cargoFeaturesRe)
		return cargoQuoted(arr, feature)
	}
	return false
}

// addCargoFeature adds feature to crate's features in toml. changed is
// false when it was already there or the crate is not declared.
func addCargoFeature(toml, crate, feature string) (out string, changed bool, err error) {
	lines := cargoLines(toml)
	t := cargoFind(lines, crate)
	quoted := strconv.Quote(feature)
	manual := cargoManual(feature, crate)

	switch {
	case t.inline >= 0:
		l := &lines[t.inline]
		idx := strings.Index(l.text, "=")
		head, rest := l.text[:idx+1], l.text[idx+1:]
		code, comment := cargoSplitComment(rest)
		body := strings.TrimSpace(code)
		trail := code[len(strings.TrimRight(code, " \t")):]
		lead := code[:len(code)-len(strings.TrimLeft(code, " \t"))]
		switch {
		case strings.HasPrefix(body, `"`) || strings.HasPrefix(body, `'`):
			body = "{ version = " + body + ", features = [" + quoted + "] }"
		case strings.HasPrefix(body, "{") && strings.HasSuffix(body, "}"):
			if cargoInlineFeaturesRe.MatchString(body) {
				arr, ok := cargoArray(lines, t.inline, cargoInlineFeaturesRe)
				if !ok || strings.Contains(arr, "\n") {
					return toml, false, manual
				}
				if cargoQuoted(arr, feature) {
					return toml, false, nil
				}
				loc := cargoInlineFeaturesRe.FindStringIndex(body)
				end := loc[1] + strings.Index(body[loc[1]:], "]")
				items := strings.TrimRight(body[loc[1]:end], " \t,")
				sep := ", "
				if strings.TrimSpace(items) == "" {
					items, sep = "", ""
				}
				body = body[:loc[1]] + items + sep + quoted + body[end:]
			} else {
				inner := strings.TrimRight(strings.TrimSuffix(body, "}"), " \t,")
				body = inner + ", features = [" + quoted + "] }"
			}
		default:
			return toml, false, manual
		}
		l.text = head + lead + body + trail + comment
		return cargoJoin(lines), true, nil

	case t.header >= 0 && t.featuresIdx >= 0:
		arr, ok := cargoArray(lines, t.featuresIdx, cargoFeaturesRe)
		if !ok || strings.Contains(arr, "\n") {
			return toml, false, manual
		}
		if cargoQuoted(arr, feature) {
			return toml, false, nil
		}
		l := &lines[t.featuresIdx]
		code, comment := cargoSplitComment(l.text)
		pad := code[len(strings.TrimRight(code, " \t")):]
		code = strings.TrimRight(code, " \t")
		open := strings.Index(code, "[")
		items := strings.TrimRight(code[open+1:len(code)-1], " \t,")
		sep := ", "
		if strings.TrimSpace(items) == "" {
			items, sep = "", ""
		}
		l.text = code[:open+1] + items + sep + quoted + "]" + pad + comment
		return cargoJoin(lines), true, nil

	case t.header >= 0:
		at := t.version
		if at < 0 {
			at = t.header
		}
		eol := lines[at].eol
		if eol == "" { // last line, no newline: give it one like the file's
			eol = "\n"
			if strings.Contains(toml, "\r\n") {
				eol = "\r\n"
			}
			lines[at].eol = eol
			lines = append(lines[:at+1], append([]cargoLine{{text: "features = [" + quoted + "]"}}, lines[at+1:]...)...)
			return cargoJoin(lines), true, nil
		}
		add := cargoLine{text: "features = [" + quoted + "]", eol: eol}
		lines = append(lines[:at+1], append([]cargoLine{add}, lines[at+1:]...)...)
		return cargoJoin(lines), true, nil
	}
	return toml, false, manual
}

const cargoKeepBackups = 20

func cargoBackupDir(name string) string {
	return filepath.Join(config.DataDir(), "cargo-backups", name)
}

// newCargoBackupID is the first of base, base-2, base-3… not taken in dir.
func newCargoBackupID(dir string, t time.Time) string {
	base := t.Format(envIDLayout)
	id := base
	for n := 2; exists(filepath.Join(dir, id+".toml")); n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	return id
}

func pruneCargoBackups(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for i := cargoKeepBackups; i < len(names); i++ {
		os.Remove(filepath.Join(dir, names[i]))
	}
}

// setCargoFeature adds feature to crate in the site's Cargo.toml, backing
// the old file up first. It returns whether it changed and the backup id.
func setCargoFeature(s sites.Site, crate, feature string) (changed bool, backup string, err error) {
	path := filepath.Join(s.Path, "Cargo.toml")
	orig, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, "", errNoCargo
	}
	if err != nil {
		return false, "", err
	}
	out, changed, err := addCargoFeature(string(orig), crate, feature)
	if err != nil || !changed {
		return false, "", err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return false, "", err
	}
	perm := fi.Mode().Perm()

	dir := cargoBackupDir(s.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, "", err
	}
	id := newCargoBackupID(dir, time.Now())
	bpath := filepath.Join(dir, id+".toml")
	if err := os.WriteFile(bpath, orig, perm); err != nil {
		os.Remove(bpath)
		return false, "", err
	}

	tmp, err := os.CreateTemp(s.Path, "Cargo.toml.laman-*")
	if err != nil {
		os.Remove(bpath)
		return false, "", err
	}
	name := tmp.Name()
	_, werr := tmp.WriteString(out)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(name, perm)
	}
	if werr == nil {
		werr = renameEnvFile(name, path)
	}
	if werr != nil {
		os.Remove(name)
		os.Remove(bpath)
		return false, "", werr
	}
	pruneCargoBackups(dir)
	return true, id, nil
}

func (d *daemon) cargoFeatureRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/reverb/cargo-feature", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Site string }
		if err := readJSON(r, &req); err != nil || req.Site == "" {
			fail(w, http.StatusBadRequest, "site required")
			return
		}
		s, ok := d.findSite(req.Site)
		if !ok || s.App != "" {
			fail(w, http.StatusNotFound, "no site %s", req.Site)
			return
		}
		if s.Kind != sites.KindRust {
			fail(w, http.StatusBadRequest, "%s is not a Laravel Rust app", s.Host)
			return
		}
		changed, backup, err := setCargoFeature(s, "laravel-rust", "reverb")
		if err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, errCargoByHand) || errors.Is(err, errNoCargo) {
				code = http.StatusConflict
			}
			fail(w, code, "%v", err)
			return
		}
		writeJSON(w, map[string]any{"changed": changed, "backup": backup})
	})
}
