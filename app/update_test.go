package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true}, {"0.1.0", "0.2.0", false}, {"0.1.0", "0.1.0", false},
		{"1.0.0", "1.0.0-rc.1", true}, {"1.0.0-rc.1", "1.0.0", false}, {"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0-rc.10", "1.0.0-rc.2", true}, {"1.0.0-beta", "1.0.0-alpha", true}, {"v0.10.0", "0.9.9", true},
		{"junk", "0.1.0", false}, {"0.1.0", "", false}, {"1.0.0-1", "1.0.0-alpha", false},
	}
	for _, c := range cases {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func serve(t *testing.T, status int, body string) *UpdateService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &UpdateService{api: srv.URL, client: srv.Client(), cur: "0.1.0"}
}

func TestCheck(t *testing.T) {
	good := `{"tag_name":"v0.2.0","body":"notes","html_url":"` + releasesPrefix + `/tag/v0.2.0","published_at":"2026-01-01T00:00:00Z"}`
	if i, err := serve(t, 200, good).Check(); err != nil || !i.Available || i.Latest != "0.2.0" {
		t.Fatalf("expected update: %+v %v", i, err)
	}
	same := `{"tag_name":"v0.1.0","html_url":"` + releasesPrefix + `/tag/v0.1.0"}`
	if i, err := serve(t, 200, same).Check(); err != nil || i.Available {
		t.Fatalf("same version must not be available: %+v %v", i, err)
	}
	evil := `{"tag_name":"v9.0.0","html_url":"https://evil.example/x"}`
	if i, _ := serve(t, 200, evil).Check(); i.Available || i.URL != "" {
		t.Fatalf("foreign URL must be ignored: %+v", i)
	}
	pre := `{"tag_name":"v9.0.0","prerelease":true,"html_url":"` + releasesPrefix + `/tag/v9.0.0"}`
	if i, _ := serve(t, 200, pre).Check(); i.Available {
		t.Fatalf("prerelease must be ignored: %+v", i)
	}
	if i, err := serve(t, 404, "").Check(); err != nil || i.Available {
		t.Fatalf("404 = no release yet: %+v %v", i, err)
	}
	if _, err := serve(t, 500, "").Check(); err == nil {
		t.Fatal("500 must error")
	}
	if _, err := serve(t, 200, "{bad").Check(); err == nil {
		t.Fatal("bad json must error")
	}
}

func TestOpenReleasePageRejectsForeign(t *testing.T) {
	u := NewUpdateService()
	for _, s := range []string{"https://evil.example", "https://github.com/RahalAmrith/shellkeep-evil", "file:///etc/passwd", releasesPrefix + "evil"} {
		if err := u.OpenReleasePage(s); err == nil {
			t.Errorf("%q should be refused", s)
		}
	}
}
