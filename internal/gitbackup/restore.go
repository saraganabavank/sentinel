package gitbackup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/storage"
)

// RestoreOptions configures a one-shot bootstrap restore. Token is the raw
// git credential (already read from --git-backup.token-file by the caller);
// RestoreIfEmpty never reads a file itself. Username defaults to
// "x-access-token" when empty -- see basicAuth.
type RestoreOptions struct {
	RepoURL  string
	Branch   string
	Path     string
	Username string
	Token    string
}

// RestoreIfEmpty is a no-op (returns false, nil) unless store currently has
// zero GitBackup resources -- i.e. a genuinely fresh install, never a
// server that has already been configured or has already restored once.
// When it does run, it clones RepoURL into a throwaway temp directory
// (always removed before returning) and applies every manifest found under
// Path/<plural>/*.yaml directly into store, via the same dependentKinds()
// dispatch table Syncer.Sync writes with -- including a previously
// backed-up GitBackup resource itself (so backup config carries forward)
// and any Secret manifests actually present (restore applies whatever
// files exist regardless of the restoring caller's own includeSecrets
// setting, since that's a property of what was pushed, not of this call).
//
// This is deliberately synchronous and returns an error on any failure:
// called from runtime.Build before any controller starts, a failed
// disaster-recovery restore must abort startup loudly rather than silently
// continue as an empty, unconfigured server.
func RestoreIfEmpty(ctx context.Context, store *storage.TypedStore, opts RestoreOptions, logger *zap.Logger) (restored bool, err error) {
	existing, err := store.ListGitBackups(ctx)
	if err != nil {
		return false, fmt.Errorf("check existing gitbackups: %w", err)
	}
	if len(existing) > 0 {
		return false, nil
	}

	tmpDir, err := os.MkdirTemp("", "sentinel-gitbackup-restore-*")
	if err != nil {
		return false, fmt.Errorf("create restore temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	branch := opts.Branch
	if branch == "" {
		branch = "main"
	}
	if _, err := openOrClone(ctx, tmpDir, opts.RepoURL, branch, basicAuth(opts.Username, opts.Token)); err != nil {
		return false, fmt.Errorf("clone restore repo: %w", err)
	}

	dumpRoot := filepath.Join(tmpDir, opts.Path)
	restoredCount := 0
	for _, k := range dependentKinds(true) {
		dir := filepath.Join(dumpRoot, k.plural)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false, fmt.Errorf("read %s dir: %w", k.plural, err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return false, fmt.Errorf("read %s/%s: %w", k.plural, entry.Name(), err)
			}
			if err := k.put(ctx, store, data); err != nil {
				return false, fmt.Errorf("restore %s/%s: %w", k.plural, entry.Name(), err)
			}
			restoredCount++
		}
	}
	if restoredCount == 0 {
		// Repo/path had nothing to restore (e.g. a brand-new, never-synced
		// repo) -- not an error, just nothing to report as restored.
		return false, nil
	}
	if logger != nil {
		logger.Info("restored resources from git-backup repo",
			zap.Int("count", restoredCount), zap.String("repo", opts.RepoURL))
	}
	return true, nil
}
