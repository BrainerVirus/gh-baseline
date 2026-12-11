package policy

import (
	"strings"
	"testing"
)

const valid = `
version: 1
profiles:
  personal:
    account: BrainerVirus
    owners: [BrainerVirus]
    exclude: ["scratch-*"]
    settings:
      delete_branch_on_merge: true
      merge: {squash: true, merge_commit: false}
    repos:
      workit:
        merge: {rebase: false}
        features: {wiki: "on"}
`

func TestParse(t *testing.T) {
	t.Run("given a valid policy, it fills the host and keeps every named setting", func(t *testing.T) {
		pol, err := Parse([]byte(valid))
		if err != nil {
			t.Fatal(err)
		}
		p := pol.Profiles["personal"]
		if p.Name != "personal" || p.Host != "github.com" {
			t.Fatalf("got name %q host %q", p.Name, p.Host)
		}
		if p.Settings.AllowUpdateBranch != nil {
			t.Fatal("an unnamed setting must stay unmanaged (nil)")
		}
	})

	cases := map[string]struct{ policy, want string }{
		"an unknown key":               {strings.Replace(valid, "delete_branch_on_merge", "delete_branch_on_merg", 1), "field delete_branch_on_merg not found"},
		"a wrong version":              {strings.Replace(valid, "version: 1", "version: 2", 1), "reads version 1"},
		"no owners":                    {strings.Replace(valid, "    owners: [BrainerVirus]\n", "", 1), "owners: name at least one"},
		"a bad account":                {strings.Replace(valid, "account: BrainerVirus", "account: not a login", 1), "is not a GitHub login"},
		"every merge method off":       {strings.Replace(valid, "merge: {squash: true, merge_commit: false}", "merge: {squash: false, merge_commit: false, rebase: false}", 1), "at least one of squash"},
		"a bad wiki mode":              {strings.Replace(valid, `wiki: "on"`, "wiki: maybe", 1), "features.wiki"},
		"a squash title alone":         {strings.Replace(valid, "merge_commit: false}", "merge_commit: false, squash_title: PR_TITLE}", 1), "go together"},
		"an override of another owner": {strings.Replace(valid, "      workit:", "      someone-else/workit:", 1), "is not in owners"},
	}
	for name, c := range cases {
		t.Run("given "+name+", it refuses the policy", func(t *testing.T) {
			_, err := Parse([]byte(c.policy))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestProfile(t *testing.T) {
	pol, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	p := pol.Profiles["personal"]

	t.Run("given owners in any case, it matches logins case-insensitively", func(t *testing.T) {
		if !p.OwnsLogin("brainervirus") || p.OwnsLogin("cpincetti") {
			t.Fatal("owner matching is wrong")
		}
	})
	t.Run("given an exclude glob, it drops matching repositories", func(t *testing.T) {
		if p.Selects("BrainerVirus", "scratch-one") || !p.Selects("BrainerVirus", "workit") {
			t.Fatal("selection is wrong")
		}
	})
	t.Run("given a repository override, it lays its fields over the profile's", func(t *testing.T) {
		s := p.For("BrainerVirus", "workit")
		if !*s.Merge.Squash || *s.Merge.MergeCommit || *s.Merge.Rebase {
			t.Fatalf("merge overlay wrong: %+v", *s.Merge)
		}
		if *s.Features.Wiki != On || !*s.DeleteBranchOnMerge {
			t.Fatal("override lost a field")
		}
		if other := p.For("BrainerVirus", "other"); other.Merge.Rebase != nil {
			t.Fatal("an override leaked to another repository")
		}
	})
}

func TestStarterParses(t *testing.T) {
	t.Run("given an account, the starter policy is itself valid", func(t *testing.T) {
		if _, err := Parse([]byte(Starter("BrainerVirus", ""))); err != nil {
			t.Fatal(err)
		}
	})
}
