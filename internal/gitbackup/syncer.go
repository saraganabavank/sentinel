package gitbackup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/saraganabavank/sentinel/internal/storage"
)

// Syncer owns one GitBackup's persistent local working tree and the
// clone/fetch/reset/dump/commit/push cycle against its configured remote.
type Syncer struct {
	WorkDir     string
	RepoURL     string
	Branch      string
	Path        string
	Auth        transport.AuthMethod
	AuthorName  string
	AuthorEmail string
}

// SyncResult summarizes one Sync call for the controller's Status.Conditions
// message -- e.g. "pushed commit 3f2a1b (7 resources, 2 changed)" or
// "up to date (7 resources, 0 changed)".
type SyncResult struct {
	Pushed       bool
	CommitSHA    string
	ChangedFiles int
	TotalFiles   int
}

func (s *Syncer) branch() string {
	if s.Branch == "" {
		return "main"
	}
	return s.Branch
}

func (s *Syncer) authorName() string {
	if s.AuthorName == "" {
		return "sentinel-gitbackup"
	}
	return s.AuthorName
}

func (s *Syncer) authorEmail() string {
	if s.AuthorEmail == "" {
		return "gitbackup@sentinel.local"
	}
	return s.AuthorEmail
}

// VerifyAccess performs a lightweight ls-remote against RepoURL using Auth,
// with no local clone -- moves a GitBackup through
// Pending->Connecting->Ready/AuthenticationFailed the same way
// ProviderController's HTTP health check does for LLMProvider.
func (s *Syncer) VerifyAccess(ctx context.Context) error {
	return verifyAccess(ctx, s.RepoURL, s.Auth)
}

// Sync opens or clones WorkDir, resets it to origin/<branch> (Sentinel's
// etcd is always the source of truth -- a manual edit made directly in the
// git repo is silently overwritten on the next sync rather than merged, a
// deliberate single-writer-per-repo assumption), mirrors every dependent
// kind's current state into Path, and commits+pushes only if something
// actually changed.
func (s *Syncer) Sync(ctx context.Context, store *storage.TypedStore, includeSecrets bool) (SyncResult, error) {
	if err := os.MkdirAll(s.WorkDir, 0o755); err != nil {
		return SyncResult{}, fmt.Errorf("create work dir: %w", err)
	}
	repo, err := openOrClone(ctx, s.WorkDir, s.RepoURL, s.branch(), s.Auth)
	if err != nil {
		return SyncResult{}, err
	}
	w, err := repo.Worktree()
	if err != nil {
		return SyncResult{}, fmt.Errorf("open worktree: %w", err)
	}
	if err := fetchAndReset(ctx, repo, w, s.branch(), s.Auth); err != nil {
		return SyncResult{}, err
	}

	dumpRoot := filepath.Join(s.WorkDir, s.Path)
	total, err := mirrorDump(ctx, dumpRoot, store, includeSecrets)
	if err != nil {
		return SyncResult{}, err
	}

	if _, err := w.Add("."); err != nil {
		return SyncResult{}, fmt.Errorf("git add: %w", err)
	}
	status, err := w.Status()
	if err != nil {
		return SyncResult{}, fmt.Errorf("git status: %w", err)
	}
	if status.IsClean() {
		return SyncResult{Pushed: false, TotalFiles: total}, nil
	}
	changed := len(status)

	commitHash, err := w.Commit(
		fmt.Sprintf("gitbackup: sync %d resources (%d changed) at %s", total, changed, time.Now().UTC().Format(time.RFC3339)),
		&git.CommitOptions{Author: &object.Signature{Name: s.authorName(), Email: s.authorEmail(), When: time.Now()}},
	)
	if err != nil {
		return SyncResult{}, fmt.Errorf("git commit: %w", err)
	}

	refSpec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", s.branch(), s.branch()))
	if err := repo.PushContext(ctx, &git.PushOptions{
		RemoteName: "origin",
		Auth:       s.Auth,
		RefSpecs:   []config.RefSpec{refSpec},
	}); err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return SyncResult{}, fmt.Errorf("git push: %w", err)
	}

	return SyncResult{Pushed: true, CommitSHA: commitHash.String(), TotalFiles: total, ChangedFiles: changed}, nil
}

// fetchAndReset fast-forwards the local worktree to origin/<branch>. A
// missing remote branch (first-ever sync, or the empty-remote-repo case
// openOrClone already handled) means there's nothing to reset onto yet --
// not an error, just a no-op.
func fetchAndReset(ctx context.Context, repo *git.Repository, w *git.Worktree, branch string, auth transport.AuthMethod) error {
	err := repo.FetchContext(ctx, &git.FetchOptions{RemoteName: "origin", Auth: auth})
	if err != nil {
		if errors.Is(err, git.NoErrAlreadyUpToDate) || errors.Is(err, transport.ErrEmptyRemoteRepository) {
			return nil
		}
		return fmt.Errorf("git fetch: %w", err)
	}
	remoteRef, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", branch), true)
	if err != nil {
		return nil
	}
	return w.Reset(&git.ResetOptions{Commit: remoteRef.Hash(), Mode: git.HardReset})
}

// mirrorDump wipes and rewrites each dependent kind's subdirectory from
// current live state -- the simplest correct way to ensure a deleted
// resource's file actually disappears from the next commit instead of
// lingering forever, with no separate stale-filename bookkeeping needed.
func mirrorDump(ctx context.Context, dumpRoot string, store *storage.TypedStore, includeSecrets bool) (total int, err error) {
	for _, k := range dependentKinds(includeSecrets) {
		dir := filepath.Join(dumpRoot, k.plural)
		if err := os.RemoveAll(dir); err != nil {
			return 0, fmt.Errorf("clear %s dir: %w", k.plural, err)
		}
		items, err := k.list(ctx, store)
		if err != nil {
			return 0, fmt.Errorf("list %s: %w", k.plural, err)
		}
		if len(items) == 0 {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, fmt.Errorf("create %s dir: %w", k.plural, err)
		}
		for _, item := range items {
			path := filepath.Join(dir, item.name+".yaml")
			if err := os.WriteFile(path, item.data, 0o644); err != nil {
				return 0, fmt.Errorf("write %s: %w", path, err)
			}
			total++
		}
	}
	return total, nil
}
