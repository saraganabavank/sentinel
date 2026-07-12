package storage

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// startTestEmbedded starts a real embedded etcd server on loopback,
// ephemeral ports chosen from a fixed test range, cleaned up via t.Cleanup.
func startTestEmbedded(t *testing.T, clientPort, peerPort int) (*EtcdClient, func()) {
	t.Helper()
	dataDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	clientURL := "http://127.0.0.1:" + strconv.Itoa(clientPort)
	peerURL := "http://127.0.0.1:" + strconv.Itoa(peerPort)

	e, err := StartEmbedded(ctx, EmbeddedOptions{
		DataDir:   filepath.Join(dataDir, "etcd"),
		ClientURL: clientURL,
		PeerURL:   peerURL,
	})
	if err != nil {
		t.Fatalf("StartEmbedded: %v", err)
	}

	client, err := NewEtcdClient(context.Background(), EtcdOptions{
		Endpoints:   []string{clientURL},
		DialTimeout: 5 * time.Second,
		Prefix:      "/sentinel-test",
	})
	if err != nil {
		e.Close()
		t.Fatalf("NewEtcdClient: %v", err)
	}

	cleanup := func() {
		_ = client.Close()
		e.Close()
	}
	return client, cleanup
}

func TestStartEmbeddedServesRealReadsAndWrites(t *testing.T) {
	client, cleanup := startTestEmbedded(t, 21379, 21380)
	defer cleanup()

	ctx := context.Background()
	if err := client.Put(ctx, "providers/demo", []byte(`{"name":"demo"}`)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := client.Get(ctx, "providers/demo")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(got) != `{"name":"demo"}` {
		t.Fatalf("Get = %q, want %q", got, `{"name":"demo"}`)
	}

	items, err := client.List(ctx, "providers")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("List returned %d items, want 1", len(items))
	}

	if err := client.Delete(ctx, "providers/demo"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := client.Get(ctx, "providers/demo"); err == nil {
		t.Fatal("Get after Delete: expected error, got nil")
	}
}

func TestBackupManagerWritesAndPrunesSnapshots(t *testing.T) {
	client, cleanup := startTestEmbedded(t, 21381, 21382)
	defer cleanup()

	ctx := context.Background()
	if err := client.Put(ctx, "datasources/demo", []byte(`{"name":"demo"}`)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	backupDir := t.TempDir()
	mgr := NewBackupManager(client, backupDir, time.Hour, 2)

	for i := 0; i < 3; i++ {
		if err := mgr.snapshotOnce(ctx); err != nil {
			t.Fatalf("snapshotOnce[%d]: %v", i, err)
		}
		// backupFilePrefix+timestamp has 1-second resolution -- sleeping
		// guarantees three distinct, orderable filenames instead of a
		// same-second collision silently overwriting the previous file.
		time.Sleep(1100 * time.Millisecond)
	}

	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("backup dir has %d files after retain=2 (%v), want 2", len(entries), names)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		if info.Size() == 0 {
			t.Fatalf("snapshot file %q is empty", e.Name())
		}
	}
}
