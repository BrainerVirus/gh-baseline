// Package policy reads the baseline policy: named profiles, each bound to one
// GitHub account and a set of owners, with the repository settings it keeps.
// A setting a profile does not name is not managed: gh-baseline never reads,
// reports or changes it.
package policy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Version is the only policy file version this build reads.
const Version = 1

// Policy is the whole file.
type Policy struct {
	Version  int                 `yaml:"version"`
	Profiles map[string]*Profile `yaml:"profiles"`
}

// Profile binds an account and its owners to the settings they keep.
type Profile struct {
	Name string `yaml:"-"`

	// Account is the gh login every API call of this profile acts as. The
	// token is fetched for this login and GitHub must confirm it before any
	// read or write.
	Account string `yaml:"account"`
	// Host is the GitHub host, github.com by default.
	Host string `yaml:"host"`
	// Owners are the users or organizations whose repositories this profile
	// may touch. A repository owned by anyone else is refused.
	Owners []string `yaml:"owners"`
	// Include and Exclude are globs over repository names (path.Match syntax,
	// matched against the name or owner/name). Include defaults to every repo.
	Include []string `yaml:"include"`
	Exclude []string `yaml:"exclude"`

	Settings Settings `yaml:"settings"`
	// Repos overrides settings for single repositories, keyed by name or
	// owner/name.
	Repos map[string]Settings `yaml:"repos"`
}

// Settings are the repository settings a profile keeps. A nil field is not
// managed.
type Settings struct {
	DeleteBranchOnMerge *bool     `yaml:"delete_branch_on_merge"`
	AllowUpdateBranch   *bool     `yaml:"allow_update_branch"`
	Merge               *Merge    `yaml:"merge"`
	Security            *Security `yaml:"security"`
	Features            *Features `yaml:"features"`
	Actions             *Actions  `yaml:"actions"`
}

// Merge holds the merge methods and the squash commit format.
type Merge struct {
	Squash        *bool   `yaml:"squash"`
	MergeCommit   *bool   `yaml:"merge_commit"`
	Rebase        *bool   `yaml:"rebase"`
	SquashTitle   *string `yaml:"squash_title"`
	SquashMessage *string `yaml:"squash_message"`
}

// Security holds the code security features.
type Security struct {
	DependabotAlerts              *bool `yaml:"dependabot_alerts"`
	DependabotFixes               *bool `yaml:"dependabot_fixes"`
	SecretScanning                *bool `yaml:"secret_scanning"`
	PushProtection                *bool `yaml:"push_protection"`
	PrivateVulnerabilityReporting *bool `yaml:"private_vulnerability_reporting"`
}

// Features holds the repository tabs.
type Features struct {
	// Wiki is on, off, or off-if-empty (turned off only when it has no pages).
	Wiki *string `yaml:"wiki"`
	// Projects is on, off, or off-if-unused (turned off only when no project
	// is linked; reading that needs the read:project token scope).
	Projects *string `yaml:"projects"`
}

// Actions holds the GitHub Actions settings.
type Actions struct {
	// DefaultToken is read, write, or read-if-declared: read-only, but only
	// when every workflow declares its own top-level permissions.
	DefaultToken *string `yaml:"default_token"`
}

// Feature and token modes.
const (
	On            = "on"
	Off           = "off"
	OffIfEmpty    = "off-if-empty"
	OffIfUnused   = "off-if-unused"
	TokenRead     = "read"
	TokenWrite    = "write"
	ReadIfDeclare = "read-if-declared"
)

var (
	loginPattern  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	squashTitles  = map[string]bool{"PR_TITLE": true, "COMMIT_OR_PR_TITLE": true}
	squashBodies  = map[string]bool{"PR_BODY": true, "COMMIT_MESSAGES": true, "BLANK": true}
	errNoProfiles = errors.New("the policy names no profiles")
)

// DefaultPath is where the policy lives when --policy is not given:
// $GH_BASELINE_POLICY, else <user config dir>/gh-baseline/policy.yaml.
func DefaultPath() (string, error) {
	if p := os.Getenv("GH_BASELINE_POLICY"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding the config directory: %w", err)
	}
	return filepath.Join(dir, "gh-baseline", "policy.yaml"), nil
}

// Load reads and validates the policy file at p.
func Load(p string) (*Policy, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("reading the policy: %w", err)
	}
	pol, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return pol, nil
}

// Parse decodes and validates a policy. Unknown keys are errors, so a typo
// never silently leaves a setting unmanaged.
func Parse(data []byte) (*Policy, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var pol Policy
	if err := dec.Decode(&pol); err != nil {
		return nil, fmt.Errorf("parsing: %w", err)
	}
	if err := pol.validate(); err != nil {
		return nil, err
	}
	return &pol, nil
}

func (p *Policy) validate() error {
	if p.Version != Version {
		return fmt.Errorf("version: got %d, this gh-baseline reads version %d", p.Version, Version)
	}
	if len(p.Profiles) == 0 {
		return errNoProfiles
	}
	for name, prof := range p.Profiles {
		if prof == nil {
			return fmt.Errorf("profile %q is empty", name)
		}
		prof.Name = name
		if prof.Host == "" {
			prof.Host = "github.com"
		}
		if err := prof.validate(); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
	}
	return nil
}

func (p *Profile) validate() error {
	if !loginPattern.MatchString(p.Account) {
		return fmt.Errorf("account: %q is not a GitHub login", p.Account)
	}
	if strings.ContainsAny(p.Host, "/: ") {
		return fmt.Errorf("host: %q must be a bare host name such as github.com", p.Host)
	}
	if len(p.Owners) == 0 {
		return errors.New("owners: name at least one user or organization")
	}
	for _, o := range p.Owners {
		if !loginPattern.MatchString(o) {
			return fmt.Errorf("owners: %q is not a GitHub user or organization", o)
		}
	}
	for _, g := range append(append([]string{}, p.Include...), p.Exclude...) {
		if _, err := path.Match(g, ""); err != nil {
			return fmt.Errorf("include/exclude: bad glob %q", g)
		}
	}
	if err := p.Settings.validate(); err != nil {
		return fmt.Errorf("settings.%w", err)
	}
	for repo, s := range p.Repos {
		if err := s.validate(); err != nil {
			return fmt.Errorf("repos.%s.%w", repo, err)
		}
		if owner, _, ok := strings.Cut(repo, "/"); ok && !p.OwnsLogin(owner) {
			return fmt.Errorf("repos.%s: owner %s is not in owners", repo, owner)
		}
	}
	return nil
}

func (s Settings) validate() error {
	if m := s.Merge; m != nil {
		if m.SquashTitle != nil && !squashTitles[*m.SquashTitle] {
			return fmt.Errorf("merge.squash_title: %q is not PR_TITLE or COMMIT_OR_PR_TITLE", *m.SquashTitle)
		}
		if m.SquashMessage != nil && !squashBodies[*m.SquashMessage] {
			return fmt.Errorf("merge.squash_message: %q is not PR_BODY, COMMIT_MESSAGES or BLANK", *m.SquashMessage)
		}
		if (m.SquashTitle == nil) != (m.SquashMessage == nil) {
			return errors.New("merge: squash_title and squash_message go together; name both or neither")
		}
		if m.SquashTitle != nil && *m.SquashTitle == "COMMIT_OR_PR_TITLE" && *m.SquashMessage != "COMMIT_MESSAGES" {
			return errors.New("merge: GitHub pairs squash_title COMMIT_OR_PR_TITLE only with squash_message COMMIT_MESSAGES")
		}
		if isFalse(m.Squash) && isFalse(m.MergeCommit) && isFalse(m.Rebase) {
			return errors.New("merge: at least one of squash, merge_commit and rebase must stay true")
		}
	}
	if f := s.Features; f != nil {
		if f.Wiki != nil && !oneOf(*f.Wiki, On, Off, OffIfEmpty) {
			return fmt.Errorf("features.wiki: %q is not on, off or off-if-empty", *f.Wiki)
		}
		if f.Projects != nil && !oneOf(*f.Projects, On, Off, OffIfUnused) {
			return fmt.Errorf("features.projects: %q is not on, off or off-if-unused", *f.Projects)
		}
	}
	if a := s.Actions; a != nil && a.DefaultToken != nil && !oneOf(*a.DefaultToken, TokenRead, TokenWrite, ReadIfDeclare) {
		return fmt.Errorf("actions.default_token: %q is not read, write or read-if-declared", *a.DefaultToken)
	}
	return nil
}

// OwnsLogin reports whether login is one of the profile's owners (GitHub
// logins are case-insensitive).
func (p *Profile) OwnsLogin(login string) bool {
	for _, o := range p.Owners {
		if strings.EqualFold(o, login) {
			return true
		}
	}
	return false
}

// Selects reports whether the profile's include and exclude globs keep the
// repository owner/name.
func (p *Profile) Selects(owner, name string) bool {
	full := owner + "/" + name
	match := func(globs []string) bool {
		for _, g := range globs {
			if ok, _ := path.Match(g, name); ok {
				return true
			}
			if ok, _ := path.Match(g, full); ok {
				return true
			}
		}
		return false
	}
	if len(p.Include) > 0 && !match(p.Include) {
		return false
	}
	return !match(p.Exclude)
}

// For returns the settings for owner/name: the profile's, with that
// repository's override (by owner/name, else by name) laid over them.
func (p *Profile) For(owner, name string) Settings {
	s := p.Settings
	o, ok := p.Repos[owner+"/"+name]
	if !ok {
		o, ok = p.Repos[name]
	}
	if !ok {
		return s
	}
	return s.overlay(o)
}

func (s Settings) overlay(o Settings) Settings {
	if o.DeleteBranchOnMerge != nil {
		s.DeleteBranchOnMerge = o.DeleteBranchOnMerge
	}
	if o.AllowUpdateBranch != nil {
		s.AllowUpdateBranch = o.AllowUpdateBranch
	}
	if o.Merge != nil {
		m := Merge{}
		if s.Merge != nil {
			m = *s.Merge
		}
		pick(&m.Squash, o.Merge.Squash)
		pick(&m.MergeCommit, o.Merge.MergeCommit)
		pick(&m.Rebase, o.Merge.Rebase)
		pick(&m.SquashTitle, o.Merge.SquashTitle)
		pick(&m.SquashMessage, o.Merge.SquashMessage)
		s.Merge = &m
	}
	if o.Security != nil {
		v := Security{}
		if s.Security != nil {
			v = *s.Security
		}
		pick(&v.DependabotAlerts, o.Security.DependabotAlerts)
		pick(&v.DependabotFixes, o.Security.DependabotFixes)
		pick(&v.SecretScanning, o.Security.SecretScanning)
		pick(&v.PushProtection, o.Security.PushProtection)
		pick(&v.PrivateVulnerabilityReporting, o.Security.PrivateVulnerabilityReporting)
		s.Security = &v
	}
	if o.Features != nil {
		f := Features{}
		if s.Features != nil {
			f = *s.Features
		}
		pick(&f.Wiki, o.Features.Wiki)
		pick(&f.Projects, o.Features.Projects)
		s.Features = &f
	}
	if o.Actions != nil {
		a := Actions{}
		if s.Actions != nil {
			a = *s.Actions
		}
		pick(&a.DefaultToken, o.Actions.DefaultToken)
		s.Actions = &a
	}
	return s
}

// Names returns the profile names in a stable order.
func (p *Policy) Names() []string {
	names := make([]string, 0, len(p.Profiles))
	for n := range p.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func pick[T any](dst **T, src *T) {
	if src != nil {
		*dst = src
	}
}

func isFalse(b *bool) bool { return b != nil && !*b }

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}
