package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SnapshotSource is satisfied by *EtcdClient (see its Snapshot method) --
// kept as an interface so BackupManager doesn't care whether the etcd it's
// backing up is embedded or external, the same "just a storage.Client" way
// the rest of this package treats both identically.
type SnapshotSource interface {
	Snapshot(ctx context.Context) (io.ReadCloser, error)
}

const backupFilePrefix = "sentinel-etcd-"

// BackupManager periodically writes a full etcd snapshot to disk -- the
// same underlying Maintenance.Snapshot API `etcdctl snapshot save` uses --
// and prunes old snapshots beyond Retain. Kubernetes/kubeadm doesn't
// automate this step itself (operators are expected to cron `etcdctl
// snapshot save` and clean up old files themselves); this is that cron job,
// running in-process instead.
type BackupManager struct {
	source   SnapshotSource
	dir      string
	interval time.Duration
	retain   int
	onError  func(error)
}

func NewBackupManager(source SnapshotSource, dir string, interval time.Duration, retain int) *BackupManager {
	return &BackupManager{source: source, dir: dir, interval: interval, retain: retain}
}

// WithErrorHandler routes backup failures (e.g. a transient etcd hiccup)
// somewhere visible instead of failing silently -- Run keeps ticking
// regardless, the same "one bad cycle doesn't kill the loop" behavior a
// real cron job has.
func (b *BackupManager) WithErrorHandler(fn func(error)) *BackupManager {
	b.onError = fn
	return b
}

// Run blocks, taking one snapshot immediately and then one per interval,
// until ctx is canceled. Meant to be launched in its own goroutine.
func (b *BackupManager) Run(ctx context.Context) {
	if err := b.snapshotOnce(ctx); err != nil {
		b.reportError(err)
	}
	ticker := time.NewTicker(b.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := b.snapshotOnce(ctx); err != nil {
				b.reportError(err)
			}
		}
	}
}

func (b *BackupManager) reportError(err error) {
	if b.onError != nil {
		b.onError(err)
	}
}

func (b *BackupManager) snapshotOnce(ctx context.Context) error {
	if err := os.MkdirAll(b.dir, 0o755); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	dest := filepath.Join(b.dir, backupFilePrefix+time.Now().UTC().Format("20060102T150405Z")+".db")
	tmp := dest + ".tmp"

	reader, err := b.source.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("open snapshot stream: %w", err)
	}
	defer reader.Close()

	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("create snapshot file: %w", err)
	}
	if _, err := io.Copy(f, reader); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("write snapshot: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("close snapshot file: %w", err)
	}
	// Renamed into place only after a full, successful write, so nothing
	// reading the backup dir ever sees a partial .db file mid-copy.
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("finalize snapshot: %w", err)
	}
	return b.prune()
}

// prune deletes the oldest snapshots beyond Retain. Filenames sort
// lexicographically in chronological order (YYYYMMDDThhmmssZ, zero-padded),
// so a plain string sort is enough -- no need to parse each name back into
// a time.Time.
func (b *BackupManager) prune() error {
	if b.retain <= 0 {
		return nil
	}
	entries, err := os.ReadDir(b.dir)
	if err != nil {
		return fmt.Errorf("list backup dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), backupFilePrefix) || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) <= b.retain {
		return nil
	}
	for _, name := range names[:len(names)-b.retain] {
		if err := os.Remove(filepath.Join(b.dir, name)); err != nil {
			return fmt.Errorf("prune old snapshot %q: %w", name, err)
		}
	}
	return nil
}
