package controllers

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/gitbackup"
	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

const (
	// gitBackupDebounce coalesces a burst of dependent-kind changes (e.g.
	// an 8-document `sentinelctl apply -f`) into one resync -- plumbing,
	// not a Spec-configurable policy.
	gitBackupDebounce            = 3 * time.Second
	defaultGitBackupSyncInterval = 300 * time.Second
	gitBackupNetworkTimeout      = 30 * time.Second
)

// GitBackupController watches /sentinel/gitbackups/ and, for each
// GitBackup, mirrors every other resource Kind as YAML into the configured
// git repo. Reconciliation is cheap (local dump + git status, no network)
// and runs on every dependent-kind change plus the informer's own periodic
// resync; an actual network round-trip (fetch+push) only happens at most
// once per Spec.SyncIntervalSeconds, tracked via
// gitbackup.LastSyncAttemptAnnotation (defined there, not here, so
// internal/gitbackup's own dump logic can strip it before ever writing a
// GitBackup's own manifest -- see dump.go's listGitBackups).
type GitBackupController struct {
	store       *storage.TypedStore
	informer    *informer.Informer[resource.GitBackup]
	queue       workqueue.Queue
	workDirRoot string
	logger      *zap.Logger
}

func NewGitBackupController(store *storage.TypedStore, workDirRoot string, logger *zap.Logger) *GitBackupController {
	queue := workqueue.New()
	nameFunc := func(gb *resource.GitBackup) string { return gb.Metadata.Name }
	return &GitBackupController{
		store:       store,
		informer:    informer.New(store.ListGitBackups, store.WatchGitBackups, nameFunc, defaultResyncPeriod, queue, logger),
		queue:       queue,
		workDirRoot: workDirRoot,
		logger:      logger,
	}
}

// Enqueue schedules a reconcile for the named GitBackup.
func (c *GitBackupController) Enqueue(name string) {
	c.queue.Add(name)
}

func (c *GitBackupController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	go c.watchDependents(ctx)
	runWorkers(ctx, 2, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

func (c *GitBackupController) Reconcile(ctx context.Context, key string) error {
	gb, ok := c.informer.Get(key)
	if !ok {
		return nil
	}
	if gb.Status.Phase == "" || gb.Status.Phase == resource.PhasePending {
		c.setPhase(ctx, gb, resource.PhaseConnecting, "Connecting", "verifying git remote access")
	}

	username, token, err := c.resolveCredentials(ctx, gb)
	if err != nil {
		c.setPhase(ctx, gb, resource.PhaseAuthenticationFailed, "SecretResolutionFailed", err.Error())
		return err
	}

	if !c.dueForNetworkSync(gb) {
		return nil
	}
	// Record the attempt (and persist it) before doing any network I/O:
	// this write changes the object enough to re-trigger our own watch, but
	// dueForNetworkSync will correctly see the fresh timestamp on that
	// immediate re-reconcile and no-op instead of looping.
	if err := c.markAttempt(ctx, gb); err != nil {
		return err
	}

	syncCtx, cancel := context.WithTimeout(ctx, gitBackupNetworkTimeout)
	defer cancel()

	syncer := &gitbackup.Syncer{
		WorkDir:     filepath.Join(c.workDirRoot, gb.Metadata.Name),
		RepoURL:     gb.Spec.RepoURL,
		Branch:      gb.Spec.Branch,
		Path:        gb.Spec.Path,
		Auth:        gitbackup.Auth(username, token),
		AuthorName:  gb.Spec.CommitAuthorName,
		AuthorEmail: gb.Spec.CommitAuthorEmail,
	}

	if err := syncer.VerifyAccess(syncCtx); err != nil {
		if gitbackup.IsAuthError(err) {
			c.setPhase(ctx, gb, resource.PhaseAuthenticationFailed, "AccessDenied", err.Error())
			return nil
		}
		c.setPhase(ctx, gb, resource.PhaseDegraded, "RemoteUnreachable", err.Error())
		return err
	}

	result, err := syncer.Sync(syncCtx, c.store, gb.Spec.IncludeSecretsOrDefault())
	if err != nil {
		c.setPhase(ctx, gb, resource.PhaseDegraded, "SyncFailed", err.Error())
		return err
	}

	if result.Pushed {
		c.setPhase(ctx, gb, resource.PhaseReady, "PushSucceeded",
			fmt.Sprintf("pushed commit %s (%d resources, %d changed)", result.CommitSHA, result.TotalFiles, result.ChangedFiles))
	} else {
		c.setPhase(ctx, gb, resource.PhaseReady, "UpToDate",
			fmt.Sprintf("up to date (%d resources, 0 changed)", result.TotalFiles))
	}
	return nil
}

// resolveCredentials mirrors ProviderController.resolveCredential: an empty
// SecretRef means an unauthenticated remote (a public repo, or a local
// file:// remote used in tests), otherwise Data["username"]/Data["token"]
// are read the same free-form-Data-map way LLMProvider/DataSource secretRef
// resolution does. An empty username is fine -- gitbackup.Auth defaults it
// to "x-access-token".
func (c *GitBackupController) resolveCredentials(ctx context.Context, gb *resource.GitBackup) (username, token string, err error) {
	if gb.Spec.SecretRef == "" {
		return "", "", nil
	}
	secret, err := c.store.GetSecret(ctx, gb.Spec.SecretRef)
	if err != nil {
		return "", "", fmt.Errorf("resolve secret %q: %w", gb.Spec.SecretRef, err)
	}
	return secret.Spec.Data["username"], secret.Spec.Data["token"], nil
}

func (c *GitBackupController) dueForNetworkSync(gb *resource.GitBackup) bool {
	last, ok := gb.Metadata.Annotations[gitbackup.LastSyncAttemptAnnotation]
	if !ok {
		return true
	}
	lastTime, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return true
	}
	interval := time.Duration(gb.Spec.SyncIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = defaultGitBackupSyncInterval
	}
	return time.Since(lastTime) >= interval
}

func (c *GitBackupController) markAttempt(ctx context.Context, gb *resource.GitBackup) error {
	if gb.Metadata.Annotations == nil {
		gb.Metadata.Annotations = make(map[string]string)
	}
	gb.Metadata.Annotations[gitbackup.LastSyncAttemptAnnotation] = time.Now().UTC().Format(time.RFC3339)
	if err := c.store.PutGitBackup(ctx, gb); err != nil {
		return fmt.Errorf("record sync attempt: %w", err)
	}
	return nil
}

// watchDependents reacts to changes across every kind a GitBackup dumps
// (ServiceAccount/Policy/PIIPolicy/PolicyBinding/LLMProvider/DataSource/
// Secret) without modifying any of their controllers: it independently
// subscribes to the same public store.Watch<Kind> methods every other
// controller's own informer already uses internally, non-blocking-signals a
// shared channel on any event, and a single debounce loop (gitBackupDebounce)
// coalesces bursts into one resync of every currently known GitBackup.
func (c *GitBackupController) watchDependents(ctx context.Context) {
	signal := make(chan struct{}, 1)
	notify := func() {
		select {
		case signal <- struct{}{}:
		default:
		}
	}

	go watchAndSignal(ctx, c.store.WatchServiceAccounts, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchPolicies, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchPIIPolicies, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchPolicyBindings, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchLLMProviders, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchDataSources, notify, c.logger)
	go watchAndSignal(ctx, c.store.WatchSecrets, notify, c.logger)

	for {
		select {
		case <-ctx.Done():
			return
		case <-signal:
			timer := time.NewTimer(gitBackupDebounce)
			drained := false
			for !drained {
				select {
				case <-signal:
				case <-timer.C:
					drained = true
				case <-ctx.Done():
					timer.Stop()
					return
				}
			}
			c.enqueueAll(ctx)
		}
	}
}

func (c *GitBackupController) enqueueAll(ctx context.Context) {
	backups, err := c.store.ListGitBackups(ctx)
	if err != nil {
		if c.logger != nil {
			c.logger.Error("list gitbackups for dependent-change resync failed", zap.Error(err))
		}
		return
	}
	for _, gb := range backups {
		c.queue.Add(gb.Metadata.Name)
	}
}

// watchAndSignal drains one Kind's raw watch channel for as long as ctx is
// alive, calling notify on every event -- generic over T so it works for
// any of the 7 dependent kinds' differently-typed WatchEvent channels
// without needing a hand-written variant per Kind.
func watchAndSignal[T any](ctx context.Context, watch func(ctx context.Context) (<-chan storage.WatchEvent[T], error), notify func(), logger *zap.Logger) {
	for ctx.Err() == nil {
		events, err := watch(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if logger != nil {
				logger.Error("gitbackup dependent watch failed, retrying", zap.Error(err))
			}
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				return
			}
			continue
		}
		for range events {
			notify()
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (c *GitBackupController) setPhase(ctx context.Context, gb *resource.GitBackup, phase resource.Phase, reason, message string) {
	if statusUnchanged(gb.Status, phase, reason) {
		return
	}
	gb.Status.Phase = phase
	gb.Status.Conditions = append(gb.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             conditionStatusFor(phase),
		Reason:             reason,
		Message:            message,
		LastTransitionTime: time.Now().UTC(),
	})
	if err := c.store.PutGitBackup(ctx, gb); err != nil && c.logger != nil {
		c.logger.Error("failed to persist gitbackup status", zap.String("gitbackup", gb.Metadata.Name), zap.Error(err))
	}
}
