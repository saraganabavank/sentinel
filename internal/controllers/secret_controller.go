package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/informer"
	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
	"github.com/saraganabavank/sentinel/internal/workqueue"
)

const secretHashAnnotation = "sentinel.io/secret-hash"

// Enqueuer lets SecretController trigger a re-reconcile on a dependent
// controller (e.g. ProviderController, DatasourceController) after rotation.
// ProviderController and DatasourceController both implement it.
type Enqueuer interface {
	Enqueue(name string)
}

// SecretController watches /sentinel/secrets/ and, when a secret's data
// actually changes, re-enqueues every provider/datasource whose secretRef
// points at it so their clients pick up the rotated credentials.
type SecretController struct {
	store       *storage.TypedStore
	providers   Enqueuer
	datasources Enqueuer
	informer    *informer.Informer[resource.Secret]
	queue       workqueue.Queue
	logger      *zap.Logger
}

func NewSecretController(store *storage.TypedStore, providers, datasources Enqueuer, logger *zap.Logger) *SecretController {
	queue := workqueue.New()
	nameFunc := func(s *resource.Secret) string { return s.Metadata.Name }
	return &SecretController{
		store:       store,
		providers:   providers,
		datasources: datasources,
		informer:    informer.New(store.ListSecrets, store.WatchSecrets, nameFunc, defaultResyncPeriod, queue, logger),
		queue:       queue,
		logger:      logger,
	}
}

func (c *SecretController) Run(ctx context.Context) error {
	informerErr := make(chan error, 1)
	go func() { informerErr <- c.informer.Run(ctx) }()
	runWorkers(ctx, 1, c.queue, c.Reconcile, c.logger)
	return <-informerErr
}

func (c *SecretController) Reconcile(ctx context.Context, key string) error {
	secret, ok := c.informer.Get(key)
	if !ok {
		return nil
	}
	hash := hashSecretData(secret.Spec.Data)
	if secret.Metadata.Annotations[secretHashAnnotation] == hash {
		// Data unchanged since the last reconcile: nothing to rotate, and
		// writing here anyway would just re-trigger our own watch forever.
		return nil
	}
	if err := c.notifyDependents(ctx, key); err != nil {
		return err
	}
	if secret.Metadata.Annotations == nil {
		secret.Metadata.Annotations = make(map[string]string)
	}
	secret.Metadata.Annotations[secretHashAnnotation] = hash
	secret.Status.Phase = resource.PhaseReady
	secret.Status.Conditions = append(secret.Status.Conditions, resource.Condition{
		Type:               "Ready",
		Status:             resource.ConditionTrue,
		Reason:             "CredentialsRotated",
		Message:            "dependent providers and datasources were re-enqueued",
		LastTransitionTime: time.Now().UTC(),
	})
	return c.store.PutSecret(ctx, secret)
}

func (c *SecretController) notifyDependents(ctx context.Context, secretName string) error {
	providers, err := c.store.ListLLMProviders(ctx)
	if err != nil {
		return err
	}
	for _, provider := range providers {
		if provider.Spec.SecretRef == secretName && c.providers != nil {
			c.providers.Enqueue(provider.Metadata.Name)
		}
	}
	datasources, err := c.store.ListDataSources(ctx)
	if err != nil {
		return err
	}
	for _, datasource := range datasources {
		if datasource.Spec.SecretRef == secretName && c.datasources != nil {
			c.datasources.Enqueue(datasource.Metadata.Name)
		}
	}
	return nil
}

func hashSecretData(data map[string]string) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(data[k])
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
