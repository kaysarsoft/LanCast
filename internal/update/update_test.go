package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"v1.2.3", "1.2.3", true},
		{"1.0", "1.0.0", true},
		{"2", "2.0.0", true},
		{"V1.0.0-rc1", "1.0.0", true},
		{"  v1.2.3+build5 ", "1.2.3", true},
		{"nightly", "", false},
		{"1.2.3.4", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := parseVersion(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseVersion(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	if compareVersions("1.0.1", "1.0.0") != 1 {
		t.Error("1.0.1 should be greater than 1.0.0")
	}
	if compareVersions("1.0.0", "1.0.0") != 0 {
		t.Error("equal versions should compare equal")
	}
	if compareVersions("0.9.9", "1.0.0") != -1 {
		t.Error("0.9.9 should be less than 1.0.0")
	}
	if compareVersions("1.10.0", "1.9.9") != 1 {
		t.Error("numeric comparison expected: 1.10.0 > 1.9.9")
	}
}

func TestFetchSourceRelease(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name": "v1.2.0",
			"html_url": "https://example.com/release/v1.2.0",
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res := fetchSource(context.Background(), "gitee", "Gitee", srv.URL, "https://example.com/repo", nil)
	if !res.ok || res.version != "1.2.0" || res.url != "https://example.com/release/v1.2.0" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestFetchSourceTagsFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/tags", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"name": "v1.0.0"},
			{"name": "v1.1.0"},
			{"name": "nightly"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res := fetchSource(context.Background(), "github", "GitHub", srv.URL, "https://example.com/repo", nil)
	if !res.ok || res.version != "1.1.0" || res.url != "https://example.com/repo/releases" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestFetchSourceNoRelease(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/tags", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("[]"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res := fetchSource(context.Background(), "gitee", "Gitee", srv.URL, "https://example.com/repo", nil)
	if !res.ok || res.version != "" || res.err != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
}
