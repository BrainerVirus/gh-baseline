# Agent contract (gh-baseline)

A `gh` extension, in Go, that keeps GitHub repository settings on a declared
baseline across accounts. The design, the v1 scope and the slices are in
[docs/plan.md](docs/plan.md); each slice is a GitHub issue. Read the plan
before changing code.

## Commands

```bash
go vet ./... && go test ./...   # until the Makefile lands (issue: scaffold)
```

## Rules

- Never call GitHub with any token but the profile account's own
  (`internal/gh.Pin`); never fall back to GH_TOKEN, GITHUB_TOKEN or gh's
  active account.
- Every write re-checks owner, fork and archived status.
- A setting the policy does not name is never read, reported or changed.
- Tests are BDD subtests ("given X, it Y") against the in-memory fake GitHub;
  no test calls the real API.
- Follow youtrack-cli and sonarless-mcp for layout, tooling, CI and releases
  (see the plan's Decisions).
