package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"laman/internal/install"
)

func TestAppLatestCheckFetchesNow(t *testing.T) {
	newest := "0.4.2"
	a := &appLatest{
		versions: map[string]string{"dbzuper": "0.4.2"},
		at:       time.Now(), // fresh cache: get() would not look again
		lookup: func(s *install.AppSpec) (string, error) {
			if s.Name == "dbzuper" {
				return newest, nil
			}
			return "1.0", nil
		},
	}
	newest = "0.5.0"
	got, failed := a.check()
	if got["dbzuper"] != "0.5.0" || len(failed) != 0 {
		t.Fatalf("check = %v, failed %v", got, failed)
	}
	if a.get()["dbzuper"] != "0.5.0" {
		t.Error("check did not update the cache")
	}
}

func TestAppLatestCheckKeepsKnownVersionOnError(t *testing.T) {
	a := &appLatest{
		versions: map[string]string{"dbzuper": "0.4.2"},
		lookup: func(s *install.AppSpec) (string, error) {
			if s.Name == "dbzuper" {
				return "", errors.New("rate limited")
			}
			return "1.0", nil
		},
	}
	got, failed := a.check()
	if got["dbzuper"] != "0.4.2" {
		t.Errorf("dbzuper = %q, want the known 0.4.2", got["dbzuper"])
	}
	if len(failed) != 1 || failed[0] != install.AppByName("dbzuper").Title {
		t.Errorf("failed = %v", failed)
	}
}

func TestAppsCheckRoute(t *testing.T) {
	f := appFixture(t, pingCmd)
	f.d.appLatest.lookup = func(s *install.AppSpec) (string, error) { return "9.9.9", nil }
	mux := http.NewServeMux()
	f.d.appRoutes(mux)
	rec := call(mux, "POST", "/api/apps/check", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Apps []struct{ Name, Latest string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, a := range body.Apps {
		if a.Latest != "9.9.9" {
			t.Errorf("%s latest = %q", a.Name, a.Latest)
		}
	}
}
