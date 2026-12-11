package gh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// ErrNoToken means gh holds no token for the account.
var ErrNoToken = errors.New("no token")

// TokenSource returns the token for account on host.
type TokenSource func(ctx context.Context, host, account string) (string, error)

// GHToken asks gh for account's own token (`gh auth token --hostname H --user A`).
// It never falls back to GH_TOKEN, GITHUB_TOKEN or gh's active account, so a
// second account logged in on the machine is never used by mistake.
func GHToken(ctx context.Context, host, account string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host, "--user", account)
	cmd.Env = cleanEnv()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("%w for %s on %s (log in with: gh auth login --hostname %s, as %s): %s",
				ErrNoToken, account, host, host, account, strings.TrimSpace(errb.String()))
		}
		return "", fmt.Errorf("running gh auth token: %w", err)
	}
	tok := strings.TrimSpace(out.String())
	if tok == "" {
		return "", fmt.Errorf("%w for %s on %s", ErrNoToken, account, host)
	}
	return tok, nil
}

// Identity is what GitHub says a token belongs to.
type Identity struct {
	Login  string
	Scopes []string // classic OAuth scopes; empty for fine-grained tokens
}

// HasScope reports whether the token carries scope (always true for
// fine-grained tokens, which have no scope header; their permissions show up
// as 403s instead).
func (i Identity) HasScope(scope string) bool {
	if len(i.Scopes) == 0 {
		return true
	}
	for _, s := range i.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// WhoAmI asks GitHub whose token this client holds.
func (c *Client) WhoAmI(ctx context.Context) (Identity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"user", http.NoBody)
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("asking GitHub who the token belongs to: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Identity{}, &HTTPError{Method: "GET", Path: "user", Status: resp.StatusCode}
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := decodeJSON(resp, &u); err != nil {
		return Identity{}, err
	}
	var scopes []string
	for _, s := range strings.Split(resp.Header.Get("X-OAuth-Scopes"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			scopes = append(scopes, s)
		}
	}
	return Identity{Login: u.Login, Scopes: scopes}, nil
}

// Pin returns a client for account on host, after GitHub confirms the token
// belongs to that account. A token for anyone else is refused.
func Pin(ctx context.Context, tokens TokenSource, o Options, account string) (*Client, Identity, error) {
	tok, err := tokens(ctx, hostOr(o.Host), account)
	if err != nil {
		return nil, Identity{}, err
	}
	o.Token = tok
	c := New(o)
	id, err := c.WhoAmI(ctx)
	if err != nil {
		return nil, Identity{}, err
	}
	if !strings.EqualFold(id.Login, account) {
		return nil, Identity{}, fmt.Errorf("the token for %s belongs to %s: refusing to act as anyone else", account, id.Login)
	}
	return c, id, nil
}

func hostOr(h string) string {
	if h == "" {
		return "github.com"
	}
	return h
}

// cleanEnv is the process environment without the variables that make gh
// answer for another account or host.
func cleanEnv() []string {
	drop := map[string]bool{"GH_TOKEN": true, "GITHUB_TOKEN": true, "GH_ENTERPRISE_TOKEN": true, "GITHUB_ENTERPRISE_TOKEN": true, "GH_HOST": true}
	var env []string
	for _, kv := range environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			env = append(env, kv)
		}
	}
	return env
}
