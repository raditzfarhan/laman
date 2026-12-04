package caddyconf

import (
	"encoding/json"
	"strings"
	"testing"

	_ "github.com/caddyserver/caddy/v2/modules/standard"

	"laman/internal/sites"
)

func input() Input {
	return Input{
		HTMLDir: `C:\p\html`, LogFile: `C:\p\logs\caddy.log`, StorageDir: `C:\p\data\caddy`,
		HTTPPort: 80, PHPPorts: []int{9100, 9101},
		Sites: []sites.Site{
			{Name: "blog", Host: "blog.test", Path: `C:\Sites\My Blog`, Root: `C:\Sites\My Blog\public`, Front: true},
			{Name: "bare", Host: "bare.test", Path: `C:\Sites\bare`, Root: `C:\Sites\bare`},
		},
		HTTPSPort:   443,
		Certs:       map[string]Cert{"blog.test": {Crt: `C:\c\blog.test.crt`, Key: `C:\c\blog.test.key`}},
		DefaultCert: Cert{Crt: `C:\c\localhost.crt`, Key: `C:\c\localhost.key`},
	}
}

func TestRenderedCaddyfileAdapts(t *testing.T) {
	out := Render(input())
	for _, want := range []string{
		"http://blog.test:80 {",
		"https://blog.test:443 {",
		`root * "C:/Sites/My Blog/public"`,
		`tls "C:/c/blog.test.crt" "C:/c/blog.test.key"`,
		"php_fastcgi 127.0.0.1:9100 127.0.0.1:9101 {",
		"http://bare.test:80 {", // no cert: HTTP only
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	js, err := Adapt(out)
	if err != nil {
		t.Fatalf("adapt: %v\n%s", err, out)
	}
	var cfg map[string]any
	if err := json.Unmarshal(js, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"blog.test"`, `"fastcgi"`, `"least_conn"`, `127.0.0.1:80"`, `127.0.0.1:443"`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("adapted JSON lacks %s", want)
		}
	}
}

func TestSiteEnvGoesToThatSiteOnly(t *testing.T) {
	in := input()
	in.SiteEnv = map[string]map[string]string{"blog.test": {"B_KEY": "two", "A_KEY": "one"}}
	out := Render(in)
	if strings.Count(out, `env A_KEY "one"`) != 2 || strings.Count(out, `env B_KEY "two"`) != 2 { // http + https blocks
		t.Fatalf("env not in both blog.test blocks:\n%s", out)
	}
	if strings.Index(out, "env A_KEY") > strings.Index(out, "env B_KEY") {
		t.Error("env lines not sorted")
	}
	bare := out[strings.Index(out, "http://bare.test"):]
	if strings.Contains(bare, "env ") {
		t.Error("bare.test got blog.test's env")
	}
	js, err := Adapt(out)
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	if !strings.Contains(string(js), `"A_KEY":"one"`) {
		t.Errorf("adapted JSON lacks the env: %s", js)
	}
}

func TestShareServesOnlyThatSiteWithoutAppKeys(t *testing.T) {
	in := input()
	in.Sites = append(in.Sites, sites.Site{Name: "db", Host: "db.test", Root: `C:\apps\dbzuper\public`, Front: true, App: "dbzuper"})
	in.SiteEnv = map[string]map[string]string{"blog.test": {"SECRET": "s"}, "db.test": {"KEY": "k"}}
	in.Shares = []Share{{Host: "blog.test", Port: 9901}, {Host: "db.test", Port: 9902}, {Host: "gone.test", Port: 9903}}
	out := Render(in)
	i := strings.Index(out, "http://:9901 {")
	if i < 0 {
		t.Fatalf("no share block:\n%s", out)
	}
	block := out[i:]
	block = block[:strings.Index(block, "\n}\n")]
	for _, want := range []string{"bind 127.0.0.1", `root * "C:/Sites/My Blog/public"`, `env HTTPS "on"`} {
		if !strings.Contains(block, want) {
			t.Errorf("share block lacks %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "SECRET") {
		t.Error("share block got the site's server env")
	}
	if strings.Contains(out, ":9902") || strings.Contains(out, ":9903") {
		t.Error("an app, or a site that no longer exists, was shared")
	}
	if _, err := Adapt(out); err != nil {
		t.Fatalf("adapt: %v", err)
	}
}

func TestRenderHTTPOnly(t *testing.T) {
	in := input()
	in.HTTPSPort = 0
	out := Render(in)
	if strings.Contains(out, "https://") || strings.Contains(out, "tls ") {
		t.Errorf("HTTPSPort 0 must render no TLS:\n%s", out)
	}
	if _, err := Adapt(out); err != nil {
		t.Fatal(err)
	}
}

func TestURL(t *testing.T) {
	cases := map[string]string{
		URL("a.test", false, 80):   "http://a.test/",
		URL("a.test", true, 443):   "https://a.test/",
		URL("a.test", true, 8443):  "https://a.test:8443/",
		URL("a.test", false, 8080): "http://a.test:8080/",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}

func TestLandingEscapes(t *testing.T) {
	out := Landing(LandingInput{Sites: []sites.Site{{Host: "a.test", Path: `C:\<x>`}}, Port: 8080, Theme: `"><x>`})
	if !strings.Contains(out, "http://a.test:8080/") || strings.Contains(out, "<x>") || !strings.Contains(out, `<html lang="en">`) {
		t.Fatalf("bad landing: %s", out)
	}
}

func TestLandingGroupsByFolder(t *testing.T) {
	out := Landing(LandingInput{
		Folders: []sites.Folder{{Dir: `C:\www`}, {Dir: `C:\www\acme`, Prefix: "ac"}},
		Sites: []sites.Site{
			{Host: "a.test", Path: `C:\www\a`, Folder: `C:\www`},
			{Host: "ac-api.test", Path: `C:\www\acme\api`, Folder: `C:\www\acme`},
			{Host: "db.test", App: "dbzuper"},
		},
		Port: 80, Theme: "dark",
	})
	for _, want := range []string{`data-theme="dark"`, `<span class="gname">www</span>`, `<span class="gname">acme</span>`, `<span class="gname">Tools</span>`, "http://ac-api.test/"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, ">Linked<") {
		t.Error("empty Linked group shown")
	}
}

func TestStaticSitesDisableFrontController(t *testing.T) {
	out := Render(input())
	blog := out[strings.Index(out, "http://blog.test:80 {"):]
	blog = blog[:strings.Index(blog, "\n}")]
	bare := out[strings.Index(out, "http://bare.test:80 {"):]
	bare = bare[:strings.Index(bare, "\n}")]
	if strings.Contains(blog, "index off") || !strings.Contains(bare, "index off") {
		t.Errorf("index off belongs only on the static site:\nblog:\n%s\nbare:\n%s", blog, bare)
	}
}

func TestSitePortsOverrideDefaultPool(t *testing.T) {
	in := input()
	in.SitePorts = map[string][]int{"bare.test": {9200}}
	out := Render(in)
	if !strings.Contains(out, "php_fastcgi 127.0.0.1:9200 {") {
		t.Errorf("bare.test should use its own pool:\n%s", out)
	}
	if !strings.Contains(out, "php_fastcgi 127.0.0.1:9100 127.0.0.1:9101 {") {
		t.Error("blog.test should keep the default pool")
	}
	if _, err := Adapt(out); err != nil {
		t.Fatal(err)
	}
}

func TestOwnDomainSharesRouteByHostName(t *testing.T) {
	in := input()
	in.DomainPort = 9950
	in.Shares = []Share{{Host: "blog.test", Hostname: "blog.example.com"}}
	out := Render(in)
	for _, want := range []string{"http://blog.example.com:9950 {", "http://:9950 {", `respond "Not shared right now." 404`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := Adapt(out); err != nil {
		t.Fatalf("adapt: %v\n%s", err, out)
	}
	in.DomainPort = 0 // tunnel not running: nothing on the domain
	if out := Render(in); strings.Contains(out, "example.com") {
		t.Error("own-domain share rendered without its tunnel")
	}
}

func TestNodeProxyAndNoticeSites(t *testing.T) {
	in := input()
	in.Sites = append(in.Sites,
		sites.Site{Name: "web", Host: "web.test", Kind: sites.KindNode, Path: `C:\Sites\web`, Root: `C:\Sites\web`},
		sites.Site{Name: "shop", Host: "shop.test", Kind: sites.KindNode, Path: `C:\Sites\shop`, Root: `C:\Sites\shop`},
		sites.Site{Name: "dock", Host: "dock.test", Kind: sites.KindProxy, Proxy: "127.0.0.1:8080"},
		sites.Site{Name: "infra", Host: "infra.test", Kind: sites.KindNone, Path: `C:\Sites\infra`, Root: `C:\Sites\infra`},
	)
	in.DevPorts = map[string]int{"shop.test": 3101}
	out := Render(in)
	block := func(host string) string {
		b := out[strings.Index(out, "http://"+host+":80 {"):]
		return b[:strings.Index(b, "\n}")]
	}
	if b := block("web.test"); !strings.Contains(b, "rewrite * /web.html") || !strings.Contains(b, "status 503") || strings.Contains(b, "php_fastcgi") {
		t.Errorf("stopped dev server should show its notice:\n%s", b)
	}
	if b := block("shop.test"); !strings.Contains(b, "reverse_proxy localhost:3101") || !strings.Contains(b, "header_up Host {upstream_hostport}") {
		t.Errorf("running dev server should be proxied:\n%s", b)
	}
	if b := block("dock.test"); !strings.Contains(b, "reverse_proxy 127.0.0.1:8080") {
		t.Errorf("proxy:\n%s", b)
	}
	if b := block("infra.test"); !strings.Contains(b, "status 404") {
		t.Errorf("not a website:\n%s", b)
	}
	if _, err := Adapt(out); err != nil {
		t.Fatalf("adapt: %v\n%s", err, out)
	}
}

func TestReverbRoute(t *testing.T) {
	in := input()
	in.Sites = []sites.Site{{Name: "acme", Host: "acme.test", Path: `C:\Sites\acme`, Root: `C:\Sites\acme\public`, Front: true},
		{Name: "blog", Host: "blog.test", Path: `C:\Sites\blog`, Root: `C:\Sites\blog\public`, Front: true}}
	in.Certs = map[string]Cert{"acme.test": {Crt: `C:\c\a.crt`, Key: `C:\c\a.key`}}
	in.ReverbPorts = map[string]int{"acme.test": 8101}
	in.Shares = []Share{{Host: "acme.test", Port: 9901}}
	out := Render(in)
	route := "reverse_proxy @reverb 127.0.0.1:8101"
	for _, head := range []string{"http://acme.test:80 {", "https://acme.test:443 {"} {
		i := strings.Index(out, head)
		if i < 0 {
			t.Fatalf("no %s block:\n%s", head, out)
		}
		b := out[i:]
		b = b[:strings.Index(b, "\n}\n")]
		r, f := strings.Index(b, route), strings.Index(b, "php_fastcgi")
		if r < 0 || f < 0 || r > f || !strings.Contains(b, "@reverb path /app /app/* /apps/*") {
			t.Errorf("%s: route missing or after php_fastcgi:\n%s", head, b)
		}
	}
	if n := strings.Count(out, "@reverb"); n != 4 {
		t.Errorf("want the route in the two acme blocks only (4 mentions), got %d:\n%s", n, out)
	}
	if strings.Contains(out[strings.Index(out, "http://:9901 {"):], "@reverb path /app /app/* /apps/*\n\treverse_proxy @reverb 127.0.0.1:8101\n\troot") {
		t.Error("share block has the route")
	}
	js, err := Adapt(out)
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	s := string(js)
	r, f := strings.Index(s, "127.0.0.1:8101"), strings.Index(s, "fastcgi")
	if r < 0 || f < 0 || r > f {
		t.Errorf("adapted routes: reverb upstream missing or after fastcgi (r=%d f=%d)", r, f)
	}
}

func TestNoticeGoStarting(t *testing.T) {
	site := sites.Site{Name: "gosite", Host: "gosite.test", Kind: sites.KindGo, Framework: "Laravel Go", DevCmd: "go run .", Path: `C:\Sites\gosite`}
	out := Notice(NoticeInput{Site: site, State: "starting", Dashboard: "http://127.0.0.1:8080/"})
	for _, want := range []string{"Laravel Go app", "Building"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "several minutes") {
		t.Error("Go notice should not carry the Rust sentence")
	}
	site.Kind, site.Framework = sites.KindRust, "Laravel Rust"
	if out := Notice(NoticeInput{Site: site, State: "starting"}); !strings.Contains(out, "several minutes") {
		t.Error("Rust notice lacks the several-minutes sentence")
	}
}

func TestGoSiteProxiesToLoopbackV4(t *testing.T) {
	in := input()
	in.Sites = []sites.Site{
		{Name: "shop", Host: "shop.test", Kind: sites.KindGo, Path: `C:\Sites\shop`, Root: `C:\Sites\shop`},
		{Name: "web", Host: "web.test", Kind: sites.KindNode, Path: `C:\Sites\web`, Root: `C:\Sites\web`},
	}
	in.DevPorts = map[string]int{"shop.test": 3150, "web.test": 3151}
	out := Render(in)
	if !strings.Contains(out, "reverse_proxy 127.0.0.1:3150") {
		t.Errorf("Go site should proxy to 127.0.0.1:3150:\n%s", out)
	}
	if !strings.Contains(out, "reverse_proxy localhost:3151") {
		t.Errorf("Node site should still proxy to localhost:3151:\n%s", out)
	}
	if _, err := Adapt(out); err != nil {
		t.Fatalf("adapt: %v\n%s", err, out)
	}
}

func TestGoSiteReverbRoute(t *testing.T) {
	in := input()
	in.Sites = []sites.Site{{Name: "shop", Host: "shop.test", Kind: sites.KindGo, Path: `C:\Sites\shop`, Root: `C:\Sites\shop`}}
	matcher := "@reverb path /app /app/* /apps/*"
	route := "reverse_proxy @reverb 127.0.0.1:8090"
	httpBlock := func(out string) string {
		b := out[strings.Index(out, "http://shop.test:80 {"):]
		return b[:strings.Index(b, "\n}\n")]
	}

	in.DevPorts = map[string]int{"shop.test": 3150}
	in.ReverbPorts = map[string]int{"shop.test": 8090}
	b := httpBlock(Render(in))
	r, d := strings.Index(b, route), strings.Index(b, "reverse_proxy 127.0.0.1:3150")
	if !strings.Contains(b, matcher) || r < 0 || d < 0 || r > d {
		t.Errorf("reverb route missing or after the dev-server proxy:\n%s", b)
	}

	in.DevPorts = nil
	b = httpBlock(Render(in))
	if !strings.Contains(b, matcher) || !strings.Contains(b, route) || !strings.Contains(b, "status 503") {
		t.Errorf("no dev port: want the reverb route and the 503 notice:\n%s", b)
	}
	// The notice rewrites every path; Caddy runs rewrite before reverse_proxy,
	// so the /app route must be a separate handle that rewrite cannot reach.
	js, err := Adapt(Render(in))
	if err != nil {
		t.Fatalf("adapt: %v", err)
	}
	s := string(js)
	if r, rw := strings.Index(s, `"reverse_proxy"`), strings.Index(s, `"rewrite"`); r < 0 || rw < 0 || r > rw {
		t.Errorf("adapted: reverb reverse_proxy must come before the notice rewrite (r=%d rw=%d)", r, rw)
	}

	in.DevPorts = map[string]int{"shop.test": 3150}
	in.ReverbPorts = nil
	if b := httpBlock(Render(in)); strings.Contains(b, "@reverb") {
		t.Errorf("no reverb port: route should be absent:\n%s", b)
	}
}
