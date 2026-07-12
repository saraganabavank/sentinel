package storage

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"go.etcd.io/etcd/server/v3/embed"
)

// EmbeddedOptions configures sentinel-server's own in-process etcd server —
// the same "no external etcd required" approach k3s uses for its embedded
// datastore mode, as opposed to kubeadm's approach of supervising etcd as a
// wholly separate static-pod process. A single-node cluster is all this
// supports: InitialCluster is always just this one member.
type EmbeddedOptions struct {
	DataDir   string
	ClientURL string
	PeerURL   string
}

// StartEmbedded starts a single-node etcd server in-process and blocks until
// it reports ready (or 60s elapses, or ctx is canceled). The returned
// *embed.Etcd must be closed by the caller (embed.Etcd.Close) once
// sentinel-server itself is shutting down — see runtime.App.Close.
//
// On a restart against a DataDir that already has a WAL, etcd's own
// bootstrap logic ignores InitialCluster/ClusterState below and resumes
// from the existing on-disk state instead — those two fields only matter
// the first time a given DataDir is started, identically to how
// `--initial-cluster-state new` behaves for a real standalone etcd binary.
func StartEmbedded(ctx context.Context, opts EmbeddedOptions) (*embed.Etcd, error) {
	clientURL, err := url.Parse(opts.ClientURL)
	if err != nil {
		return nil, fmt.Errorf("parse etcd client url: %w", err)
	}
	peerURL, err := url.Parse(opts.PeerURL)
	if err != nil {
		return nil, fmt.Errorf("parse etcd peer url: %w", err)
	}

	cfg := embed.NewConfig()
	cfg.Dir = opts.DataDir
	cfg.Name = "sentinel"
	cfg.Logger = "zap"
	cfg.LogLevel = "error"
	cfg.ListenClientUrls = []url.URL{*clientURL}
	cfg.AdvertiseClientUrls = []url.URL{*clientURL}
	cfg.ListenPeerUrls = []url.URL{*peerURL}
	cfg.AdvertisePeerUrls = []url.URL{*peerURL}
	cfg.InitialCluster = cfg.Name + "=" + peerURL.String()
	cfg.ClusterState = embed.ClusterStateFlagNew

	e, err := embed.StartEtcd(cfg)
	if err != nil {
		return nil, fmt.Errorf("start embedded etcd: %w", err)
	}
	select {
	case <-e.Server.ReadyNotify():
		return e, nil
	case startErr := <-e.Err():
		e.Close()
		return nil, fmt.Errorf("embedded etcd failed to start: %w", startErr)
	case <-time.After(60 * time.Second):
		e.Server.Stop()
		return nil, fmt.Errorf("embedded etcd took too long to start")
	case <-ctx.Done():
		e.Close()
		return nil, ctx.Err()
	}
}
