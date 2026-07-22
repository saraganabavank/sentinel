package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/saraganabavank/sentinel/internal/gitbackup"
)

// gitBackupVerifyTimeout bounds the ls-remote check below -- long enough for
// a slow/unreachable host to fail cleanly, short enough not to hang an
// interactive prompt (e.g. hack/demo/demo.sh) indefinitely.
const gitBackupVerifyTimeout = 15 * time.Second

// NewCmdGitBackup groups gitbackup-related utility subcommands. Unlike every
// other sentinelctl command, these don't talk to a running Sentinel server
// at all -- verify runs entirely client-side against the git remote itself,
// so it works before a server even exists (e.g. hack/demo/demo.sh's
// interactive setup prompt, validating a token before ever starting
// sentinel-server or applying a GitBackup resource).
func NewCmdGitBackup() *cobra.Command {
	root := &cobra.Command{
		Use:   "gitbackup",
		Short: "Utilities for the GitBackup disaster-recovery mechanism",
	}
	root.AddCommand(newCmdGitBackupVerify())
	return root
}

func newCmdGitBackupVerify() *cobra.Command {
	var repoURL, username, tokenFile string
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Check that a git repo URL and credential actually work",
		Long: "verify performs a lightweight ls-remote against --repo-url using --username/\n" +
			"--token-file, with no local clone and no GitBackup resource involved --\n" +
			"useful for validating a git URL/token before ever applying a GitBackup\n" +
			"resource or restarting sentinel-server with --git-backup.enabled.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if repoURL == "" {
				return fmt.Errorf("--repo-url is required")
			}
			var token string
			if tokenFile != "" {
				data, err := os.ReadFile(tokenFile)
				if err != nil {
					return fmt.Errorf("read --token-file: %w", err)
				}
				token = strings.TrimSpace(string(data))
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), gitBackupVerifyTimeout)
			defer cancel()
			if err := gitbackup.VerifyRemote(ctx, repoURL, username, token); err != nil {
				if gitbackup.IsAuthError(err) {
					return fmt.Errorf("authentication rejected by remote: %w", err)
				}
				return fmt.Errorf("could not reach or access %s: %w", repoURL, err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "OK: repo URL and credential verified")
			return nil
		},
	}
	cmd.Flags().StringVar(&repoURL, "repo-url", "", "git remote URL to verify")
	cmd.Flags().StringVar(&username, "username", "", "git username (default: x-access-token)")
	cmd.Flags().StringVar(&tokenFile, "token-file", "", "path to a file containing the git token/credential (omit for an unauthenticated/public repo)")
	return cmd
}
