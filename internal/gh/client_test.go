package gh

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeGitHub(t *testing.T, login string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			if r.Header.Get("Authorization") != "Bearer tok-"+login {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("X-OAuth-Scopes", "repo, workflow")
			_, _ = w.Write([]byte(`{"login":"` + login + `"}`))
		case strings.HasSuffix(r.URL.Path, "/has.wiki.git/info/refs"):
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, ".wiki.git/info/refs"):
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func tokensFor(login string) TokenSource {
	return func(context.Context, string, string) (string, error) { return "tok-" + login, nil }
}

func TestPin(t *testing.T) {
	ctx := context.Background()

	t.Run("given a token GitHub confirms for the account, it returns a pinned client", func(t *testing.T) {
		srv := fakeGitHub(t, "BrainerVirus")
		c, id, err := Pin(ctx, tokensFor("BrainerVirus"), Options{APIBase: srv.URL, WebBase: srv.URL}, "brainervirus")
		if err != nil || c == nil || id.Login != "BrainerVirus" {
			t.Fatalf("got %v %+v", err, id)
		}
		if !id.HasScope("repo") || id.HasScope("read:project") {
			t.Fatalf("scopes wrong: %v", id.Scopes)
		}
	})

	t.Run("given a token that belongs to another account, it refuses", func(t *testing.T) {
		srv := fakeGitHub(t, "cpincetti")
		_, _, err := Pin(ctx, tokensFor("cpincetti"), Options{APIBase: srv.URL}, "BrainerVirus")
		if err == nil || !strings.Contains(err.Error(), "belongs to cpincetti") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("given no token for the account, it passes the error on", func(t *testing.T) {
		none := func(context.Context, string, string) (string, error) { return "", ErrNoToken }
		if _, _, err := Pin(ctx, none, Options{}, "BrainerVirus"); !errors.Is(err, ErrNoToken) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestREST(t *testing.T) {
	t.Run("given a 404, it returns an HTTPError with the status", func(t *testing.T) {
		srv := fakeGitHub(t, "x")
		err := New(Options{APIBase: srv.URL}).REST(context.Background(), "GET", "repos/a/b", nil, nil)
		if StatusOf(err) != http.StatusNotFound || !strings.Contains(err.Error(), "Not Found") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestWikiHasPages(t *testing.T) {
	srv := fakeGitHub(t, "x")
	c := New(Options{APIBase: srv.URL, WebBase: srv.URL, Token: "t"})
	t.Run("given a wiki git repository, it reports pages", func(t *testing.T) {
		if ok, err := c.WikiHasPages(context.Background(), "o", "has"); err != nil || !ok {
			t.Fatalf("got %v %v", ok, err)
		}
	})
	t.Run("given none, it reports no pages", func(t *testing.T) {
		if ok, err := c.WikiHasPages(context.Background(), "o", "none"); err != nil || ok {
			t.Fatalf("got %v %v", ok, err)
		}
	})
}

func TestCleanEnv(t *testing.T) {
	t.Run("given tokens and a host in the environment, gh never sees them", func(t *testing.T) {
		old := environ
		environ = func() []string { return []string{"GH_TOKEN=a", "GITHUB_TOKEN=b", "GH_HOST=x", "PATH=/bin"} }
		defer func() { environ = old }()
		if got := cleanEnv(); len(got) != 1 || got[0] != "PATH=/bin" {
			t.Fatalf("got %v", got)
		}
	})
}
