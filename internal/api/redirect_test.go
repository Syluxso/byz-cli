package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenIsNotFollowedOffHost(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(other.Close)
	iam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/stolen", http.StatusFound)
	}))
	t.Cleanup(iam.Close)

	err := New(iam.URL, "tok").Do(context.Background(), http.MethodGet, "/api/v1/admin/iam/ping", nil, nil)
	if err == nil {
		t.Fatal("redirect with a token was followed")
	}
	if hits != 0 {
		t.Fatalf("other host saw %d requests", hits)
	}
}

func TestSameHostRedirectKeepsTheToken(t *testing.T) {
	var srv *httptest.Server
	var auth string
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/go" {
			http.Redirect(w, r, srv.URL+"/land", http.StatusFound)
			return
		}
		auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	if err := New(srv.URL, "tok").Do(context.Background(), http.MethodGet, "/go", nil, nil); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tok" {
		t.Fatalf("auth %q", auth)
	}
}

func TestSchemeDowngradeIsRefused(t *testing.T) {
	prev, err := http.NewRequest(http.MethodGet, "https://iam.example/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	prev.Header.Set("Authorization", "Bearer t")
	next, err := http.NewRequest(http.MethodGet, "http://iam.example/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := refuseTokenRedirect(next, []*http.Request{prev}); err == nil {
		t.Fatal("https to http was allowed")
	}
}
