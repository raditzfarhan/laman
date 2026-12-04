package install

import (
	"strings"
	"testing"
)

func goFixture() []goRelease {
	file := func(v string) []goFile {
		return []goFile{
			{Filename: v + ".linux-amd64.tar.gz", OS: "linux", Arch: "amd64", SHA256: "aa", Kind: "archive"},
			{Filename: v + ".windows-amd64.zip", OS: "windows", Arch: "amd64", SHA256: "bb", Kind: "archive"},
			{Filename: v + ".windows-amd64.msi", OS: "windows", Arch: "amd64", SHA256: "cc", Kind: "installer"},
		}
	}
	return []goRelease{
		{Version: "go1.28rc1", Stable: false, Files: file("go1.28rc1")},
		{Version: "go1.27.3", Stable: true, Files: file("go1.27.3")},
		{Version: "go1.26.9", Stable: true, Files: file("go1.26.9")},
	}
}

func TestPickGo(t *testing.T) {
	rels := goFixture()
	for want, ver := range map[string]string{"": "go1.27.3", "1.26": "go1.26.9", "1.27.3": "go1.27.3", "go1.27.3": "go1.27.3"} {
		r, f, err := pickGo(rels, want)
		if err != nil {
			t.Fatalf("want %q: %v", want, err)
		}
		if r.Version != ver || f.Filename != ver+".windows-amd64.zip" || f.SHA256 != "bb" {
			t.Errorf("want %q: got %s %s", want, r.Version, f.Filename)
		}
	}
	if _, _, err := pickGo(rels, "1.25"); err == nil || !strings.Contains(err.Error(), "no Go 1.25") {
		t.Errorf("1.25: got %v", err)
	}
	bare := []goRelease{{Version: "go1.27.3", Stable: true, Files: []goFile{{Filename: "x.linux-amd64.tar.gz", OS: "linux", Arch: "amd64", Kind: "archive"}}}}
	if _, _, err := pickGo(bare, ""); err == nil {
		t.Error("expected an error for a release without a windows-amd64 archive")
	}
}

func TestPickGoUnsafeName(t *testing.T) {
	for _, name := range []string{"../x.windows-amd64.zip", `a\b.windows-amd64.zip`, "a/b.windows-amd64.zip", "c:x.windows-amd64.zip"} {
		rels := []goRelease{{Version: "go1.27.3", Stable: true, Files: []goFile{{Filename: name, OS: "windows", Arch: "amd64", SHA256: "bb", Kind: "archive"}}}}
		if _, _, err := pickGo(rels, ""); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestGoVersionParse(t *testing.T) {
	if v := parseGoVersion("go version go1.27.3 windows/amd64\n"); v != "1.27.3" {
		t.Errorf("got %q", v)
	}
	if v := parseGoVersion("not go at all"); v != "" {
		t.Errorf("got %q", v)
	}
}

func TestGoAtLeast(t *testing.T) {
	if !VersionAtLeast("1.27.3", "1.27") {
		t.Error("1.27.3 >= 1.27")
	}
	if VersionAtLeast("1.26.9", "1.27") {
		t.Error("1.26.9 < 1.27")
	}
}
