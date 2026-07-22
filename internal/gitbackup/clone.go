package gitbackup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitHTTP "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/memory"
)

// basicAuth builds go-git's HTTP Basic Auth for a token, or nil for an
// unauthenticated connection (a public repo, or a local file:// remote used
// in tests). username defaults to "x-access-token" (the GitHub/GitLab
// personal-access-token convention: username can be any non-empty string)
// when empty, but some providers (e.g. Bitbucket app passwords) require the
// real account username instead, so callers may override it.
func basicAuth(username, token string) transport.AuthMethod {
	if token == "" {
		return nil
	}
	if username == "" {
		username = "x-access-token"
	}
	return &gitHTTP.BasicAuth{Username: username, Password: token}
}

// Auth is basicAuth exported for internal/controllers.GitBackupController --
// keeps every go-git type reference contained in this package so the
// controller only ever calls gitbackup.Auth(username, token), never names a
// go-git type itself, matching the existing "controller wraps an
// internal/* logic package" layering (e.g. ProviderController never
// imports langchaingo directly, only internal/llm).
func Auth(username, token string) transport.AuthMethod {
	return basicAuth(username, token)
}

// VerifyRemote checks a repo URL and credential with no local clone and no
// GitBackup resource involved at all -- used by `sentinelctl gitbackup
// verify` so a git URL/username/token can be validated client-side (e.g.
// hack/demo/demo.sh's interactive setup prompt) before ever applying a
// GitBackup resource or starting a server.
func VerifyRemote(ctx context.Context, repoURL, username, token string) error {
	return verifyAccess(ctx, repoURL, basicAuth(username, token))
}

// IsAuthError reports whether err is go-git rejecting a credential
// (authentication/authorization failure) as opposed to a connectivity/other
// error -- the git-native equivalent of ProviderController's 401/403 check,
// exported for the same layering reason as Auth above.
func IsAuthError(err error) bool {
	return errors.Is(err, transport.ErrAuthenticationRequired) || errors.Is(err, transport.ErrAuthorizationFailed)
}

// openOrClone opens an existing local clone at dir, or clones repoURL/branch
// into it if dir has no .git yet. Handles the empty-remote-repository case
// (a brand-new repo with zero commits, or the throwaway bare repo used in
// verification) by falling back to a fresh local repo with origin
// configured but no history -- the first Sync still works, it just has
// nothing to fetch/reset onto yet.
func openOrClone(ctx context.Context, dir, repoURL, branch string, auth transport.AuthMethod) (*git.Repository, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return git.PlainOpen(dir)
	}
	repo, err := git.PlainCloneContext(ctx, dir, false, &git.CloneOptions{
		URL:           repoURL,
		Auth:          auth,
		ReferenceName: plumbing.NewBranchReferenceName(branch),
		SingleBranch:  true,
	})
	if err == nil {
		return repo, nil
	}
	if !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return nil, fmt.Errorf("clone %s: %w", repoURL, err)
	}
	// PlainInit alone defaults to go-git's own DefaultBranch ("master"),
	// not the configured branch -- since Sync's push/reset logic always
	// targets refs/heads/<branch> by name, an uncorrected mismatch here
	// means the first-ever commit lands on a branch nothing else ever looks
	// at, and the push silently pushes an empty/nonexistent ref instead of
	// erroring. PlainInitWithOptions' DefaultBranch fixes the new repo's
	// initial branch to match branch from the start.
	repo, err = git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName(branch)},
	})
	if err != nil {
		return nil, fmt.Errorf("init empty repo at %s: %w", dir, err)
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{repoURL}}); err != nil {
		return nil, fmt.Errorf("create origin remote: %w", err)
	}
	return repo, nil
}

// verifyAccess performs a lightweight ls-remote against repoURL using auth,
// with no local clone -- the git-native equivalent of ProviderController's
// HTTP health check. An empty remote (a brand-new repo, or the throwaway
// bare repo used in verification) is a legitimate first-sync state, not a
// failure -- go-git still returns ErrEmptyRemoteRepository from a bare
// ls-remote in that case, so it's treated as success here the same way
// openOrClone treats it as "nothing to fetch yet," not an error.
func verifyAccess(ctx context.Context, repoURL string, auth transport.AuthMethod) error {
	remote := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{repoURL}})
	_, err := remote.ListContext(ctx, &git.ListOptions{Auth: auth})
	if err != nil && !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return err
	}
	return nil
}
