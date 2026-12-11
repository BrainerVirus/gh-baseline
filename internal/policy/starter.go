package policy

import (
	"fmt"
	"strings"
)

// Starter returns a commented policy for account, with one profile named
// after the account that keeps the recommended baseline on every repository
// the account owns.
func Starter(account, host string) string {
	if host == "" {
		host = "github.com"
	}
	name := strings.ToLower(account)
	return fmt.Sprintf(`# gh-baseline policy. Each profile acts as one GitHub account and may only
# touch repositories of its owners; a setting a profile does not name is left
# alone. Preview with: gh baseline plan    Apply with: gh baseline apply
version: 1
profiles:
  %[1]s:
    account: %[2]s          # every call of this profile uses this login's token
    host: %[3]s
    owners: [%[2]s]         # add organizations you administer, or keep them in their own profile
    # include: ["*"]        # repository name globs (default: all, forks and archived never)
    # exclude: ["scratch-*"]
    settings:
      delete_branch_on_merge: true
      allow_update_branch: true
      security:
        dependabot_alerts: true
        secret_scanning: true            # public repositories, or plans that include it
        push_protection: true
        private_vulnerability_reporting: true
      features:
        wiki: off-if-empty               # on | off | off-if-empty
      actions:
        default_token: read-if-declared  # read | write | read-if-declared
    # Per-repository overrides, by name or owner/name:
    # repos:
    #   my-service:
    #     merge: {squash: true, merge_commit: false, rebase: false,
    #             squash_title: PR_TITLE, squash_message: BLANK}
    #     security: {dependabot_fixes: true}
`, name, account, host)
}
