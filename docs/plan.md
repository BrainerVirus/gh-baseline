# gh-baseline: plan for v1

A `gh` extension that keeps GitHub repository settings on a declared baseline,
for every repository you own today and the ones you create later, across more
than one account. It was born from a one-off bash script (2026-12-11) that
applied this baseline to 47 BrainerVirus repositories; gh-baseline makes it
repeatable, portable (Linux, macOS, Windows) and safe with several accounts.

Each slice below is a GitHub issue. Work them in order; each is one PR.

## Decisions (made with the owner, 2026-12-11)

- **Shape:** a gh extension (`gh extension install BrainerVirus/gh-baseline`),
  written in Go, released with `cli/gh-extension-precompile`. Not a standalone
  CLI (gh already owns login, hosts and upgrades), not Terraform (state files),
  not safe-settings (organizations only).
- **Pattern:** declared state, then plan, then apply. Read the live settings,
  diff them against the policy, write only the differences, read back to
  confirm. No state file; a second run plans nothing. `check` exits non-zero
  on drift for scheduled CI.
- **Accounts:** each profile names one `account`. Its token comes from
  `gh auth token --hostname H --user ACCOUNT` with GH_TOKEN, GITHUB_TOKEN and
  GH_HOST removed from gh's environment, so neither the active account nor a
  folder-based gh wrapper can switch identities. GitHub must confirm the login
  (`GET /user`) before anything runs. Every write re-checks that the repository
  is owned by one of the profile's `owners`, is not a fork and is not archived.
- **v1 scope:** the settings the 2026-12-11 script applied (table below).
  Rulesets come in v2.
- **Repo conventions:** the same as youtrack-cli and sonarless-mcp: cobra,
  a Makefile that CI and local runs share, tools pinned in `tools/go.mod`,
  golangci-lint v2 (gofumpt, goimports), deadcode, govulncheck, every action
  pinned to a SHA, actionlint and zizmor, a lint job plus a 3-OS test matrix,
  BDD-style subtests ("given X, it Y"), tag-driven releases.

## Policy file

`$GH_BASELINE_POLICY`, else `<user config dir>/gh-baseline/policy.yaml`, else
`--policy PATH`. Strict YAML: an unknown key is an error, so a typo never
silently leaves a setting unmanaged. A setting a profile does not name is not
managed at all. `internal/policy` (done) parses and validates it; see
`internal/policy/starter.go` for the commented starter file.

```yaml
version: 1
profiles:
  personal:
    account: BrainerVirus
    host: github.com
    owners: [BrainerVirus]
    exclude: ["scratch-*"]
    settings:
      delete_branch_on_merge: true
      allow_update_branch: true
      merge: {squash: true, merge_commit: false, rebase: false,
              squash_title: PR_TITLE, squash_message: BLANK}
      security: {dependabot_alerts: true, dependabot_fixes: true,
                 secret_scanning: true, push_protection: true,
                 private_vulnerability_reporting: true}
      features: {wiki: off-if-empty, projects: off-if-unused}
      actions: {default_token: read-if-declared}
    repos:                      # per-repository overrides
      workit: {features: {wiki: "on"}}
  work:
    account: cpincetti
    owners: [some-org]
    include: ["service-*"]
    settings: {delete_branch_on_merge: true}
```

## v1 settings and their endpoints

| Policy key | Read | Write | Notes |
| --- | --- | --- | --- |
| `delete_branch_on_merge`, `allow_update_branch` | `GET repos/O/R` | `PATCH repos/O/R` | |
| `merge.squash/merge_commit/rebase` | `allow_squash_merge`, `allow_merge_commit`, `allow_rebase_merge` | `PATCH repos/O/R` | refuse a plan that would leave no method on |
| `merge.squash_title/squash_message` | `squash_merge_commit_title/_message` | `PATCH` both together | valid pairs validated in policy |
| `security.dependabot_alerts` | `GET repos/O/R/vulnerability-alerts` (204 on, 404 off) | `PUT` / `DELETE` | apply before fixes |
| `security.dependabot_fixes` | `GET repos/O/R/automated-security-fixes` `{enabled}` | `PUT` / `DELETE` | needs alerts on |
| `security.secret_scanning`, `push_protection` | `security_and_analysis.*.status` on the repo | `PATCH repos/O/R` `{security_and_analysis:{…}}` | missing field = not available on this repo/plan: skip with reason, not failure |
| `security.private_vulnerability_reporting` | `GET repos/O/R/private-vulnerability-reporting` `{enabled}` | `PUT` / `DELETE` | public repos only |
| `features.wiki` on/off/off-if-empty | `has_wiki`; pages via `Client.WikiHasPages` (done) | `PATCH has_wiki` | unknown page state keeps it on |
| `features.projects` on/off/off-if-unused | `has_projects`; GraphQL `repository{projectsV2{totalCount}}` | `PATCH has_projects` | needs `read:project`; without it skip with one hint line (`Identity.HasScope`, done) |
| `actions.default_token` read/write/read-if-declared | `GET repos/O/R/actions/permissions/workflow` | `PUT …/workflow {default_workflow_permissions}` | read-if-declared: every `.github/workflows/*.y*ml` has a top-level `permissions:` key (parse YAML, not grep) |

Repository discovery: an owner equal to the account uses
`GET user/repos?affiliation=owner&per_page=100` (private included); an
organization uses `GET orgs/O/repos?type=all`. Drop forks and archived repos,
then apply `include`/`exclude` (`Profile.Selects`, done). `--repo O/R` narrows
the run and must name an owner of the profile.

## Commands and exit codes

- `gh baseline init [--account A] [--host H] [--force]`: writes the starter
  policy (account defaults to `gh api user`'s login).
- `gh baseline plan [--profile P]... [--repo O/R]... [--json]`: what would change.
- `gh baseline apply [same flags] [--yes]`: plan, then ask the user to type
  the account name (or `--yes`; refuse without a terminal and without --yes),
  apply in dependency order, read back each changed setting.
- `gh baseline check [same flags] [--json]`: plan for CI; exit 3 on drift.
- `gh baseline version`.

Exit codes, never reused: 0 ok (no drift), 1 failure, 2 cancelled, 3 drift
(`check`, and `plan --exit-code`), 4 auth (no token, or the token belongs to
someone else).

Plan output (text):

```
profile personal: BrainerVirus on github.com, 47 repositories, 6 changes
BrainerVirus/workit
  ~ security.secret_scanning   disabled -> enabled
  ~ features.wiki              on -> off   (no pages)
BrainerVirus/private-thing
  - security.secret_scanning   not available on this repository
```

## Layout

```
cmd/gh-baseline/main.go     thin main, os.Exit once
internal/build              Version, Commit, Date (ldflags)
internal/clierr             exit codes and error types
internal/policy             policy model, parse, validate, overlay   (done, tested)
internal/gh                 pinned REST/GraphQL client, token, wiki probe (done, tested)
internal/baseline           discovery, settings registry, plan, apply
internal/cli                cobra commands
```

`internal/baseline` design: a registry of `Setting` values, each with
`Key`, `Wants(settings) (desired, managed)`, `Read(ctx, repo)`,
`Apply(ctx, repo, desired)` and an `Order` (alerts before fixes). Tests run
against an in-memory fake GitHub (httptest) that implements every endpoint in
the table with state, so the key test is idempotence: apply, then plan again
and expect zero changes.

## State on 2026-12-11

Done: `go.mod`, `internal/policy` (+ tests), `internal/gh` client, account
pinning, wiki probe (+ tests). `go vet` and `go test ./...` pass.
Not done: everything from issue "scaffold" on (Makefile, CI, release, cli,
baseline). See the issues and the local Workit handoff.
