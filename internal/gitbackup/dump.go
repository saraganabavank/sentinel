// Package gitbackup implements the actual git mechanics (clone/fetch/reset/
// commit/push, and the one-shot bootstrap restore) behind the GitBackup
// resource -- used by both internal/controllers.GitBackupController (the
// ongoing sync loop) and internal/runtime.Build (the one-shot restore before
// any controller starts), the same "controller wraps an internal/* logic
// package" convention internal/llm and internal/mcp already follow.
package gitbackup

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/saraganabavank/sentinel/internal/resource"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// namedYAML is one resource's dumped manifest: name (for the filename) plus
// its apiVersion/kind/metadata/spec-only YAML (Status deliberately never
// makes it in -- see dumpList).
type namedYAML struct {
	name string
	data []byte
}

// dependentKind is one Kind's list/put pair: list produces every current
// instance as a namedYAML manifest (Status stripped), put decodes one such
// manifest back into the store. Sync uses list; RestoreIfEmpty uses put.
type dependentKind struct {
	plural string
	list   func(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error)
	put    func(ctx context.Context, store *storage.TypedStore, data []byte) error
}

// dependentKinds returns every Kind a GitBackup dumps/restores. Secret is
// included only when includeSecrets is true (see GitBackupSpec.IncludeSecrets)
// -- everything else is unconditional, including GitBackup itself, so a
// restore carries its own backup configuration forward.
func dependentKinds(includeSecrets bool) []dependentKind {
	kinds := []dependentKind{
		{plural: "serviceaccounts", list: listServiceAccounts, put: putServiceAccount},
		{plural: "policies", list: listPolicies, put: putPolicy},
		{plural: "piipolicies", list: listPIIPolicies, put: putPIIPolicy},
		{plural: "policybindings", list: listPolicyBindings, put: putPolicyBinding},
		{plural: "providers", list: listProviders, put: putProvider},
		{plural: "datasources", list: listDataSources, put: putDataSource},
	}
	if includeSecrets {
		kinds = append(kinds, dependentKind{plural: "secrets", list: listSecrets, put: putSecret})
	}
	kinds = append(kinds, dependentKind{plural: "gitbackups", list: listGitBackups, put: putGitBackup})
	return kinds
}

// dumpList marshals items to YAML after clearing Status on each -- Status
// (Phase/Conditions) churns independently of any real spec change (e.g. a
// flapping health check), so leaving it in would produce a spurious commit
// on every flap and defeat "git-diffable". Only apiVersion/kind/metadata/
// spec survive, which is exactly what `sentinelctl apply -f` accepts back
// in unchanged.
func dumpList[T any](items []*T, nameOf func(*T) string, clearStatus func(*T)) ([]namedYAML, error) {
	out := make([]namedYAML, 0, len(items))
	for _, item := range items {
		clearStatus(item)
		data, err := yaml.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("marshal %q: %w", nameOf(item), err)
		}
		out = append(out, namedYAML{name: nameOf(item), data: data})
	}
	return out, nil
}

func listServiceAccounts(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListServiceAccounts(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.ServiceAccount) string { return o.Metadata.Name },
		func(o *resource.ServiceAccount) { o.Status = resource.Status{} })
}

func putServiceAccount(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.ServiceAccount
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode ServiceAccount: %w", err)
	}
	return store.PutServiceAccount(ctx, &obj)
}

func listPolicies(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListPolicies(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.Policy) string { return o.Metadata.Name },
		func(o *resource.Policy) { o.Status = resource.Status{} })
}

func putPolicy(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.Policy
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode Policy: %w", err)
	}
	return store.PutPolicy(ctx, &obj)
}

func listPIIPolicies(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListPIIPolicies(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.PIIPolicy) string { return o.Metadata.Name },
		func(o *resource.PIIPolicy) { o.Status = resource.Status{} })
}

func putPIIPolicy(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.PIIPolicy
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode PIIPolicy: %w", err)
	}
	return store.PutPIIPolicy(ctx, &obj)
}

func listPolicyBindings(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListPolicyBindings(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.PolicyBinding) string { return o.Metadata.Name },
		func(o *resource.PolicyBinding) { o.Status = resource.Status{} })
}

func putPolicyBinding(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.PolicyBinding
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode PolicyBinding: %w", err)
	}
	return store.PutPolicyBinding(ctx, &obj)
}

func listProviders(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListLLMProviders(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.LLMProvider) string { return o.Metadata.Name },
		func(o *resource.LLMProvider) { o.Status = resource.Status{} })
}

func putProvider(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.LLMProvider
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode LLMProvider: %w", err)
	}
	return store.PutLLMProvider(ctx, &obj)
}

func listDataSources(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListDataSources(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.DataSource) string { return o.Metadata.Name },
		func(o *resource.DataSource) { o.Status = resource.Status{} })
}

func putDataSource(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.DataSource
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode DataSource: %w", err)
	}
	return store.PutDataSource(ctx, &obj)
}

func listSecrets(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.Secret) string { return o.Metadata.Name },
		func(o *resource.Secret) { o.Status = resource.Status{} })
}

func putSecret(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.Secret
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode Secret: %w", err)
	}
	return store.PutSecret(ctx, &obj)
}

// LastSyncAttemptAnnotation records when GitBackupController last attempted
// a real network sync (see gitBackupController.markAttempt in
// internal/controllers) -- exported so listGitBackups below can strip it
// before dumping.
const LastSyncAttemptAnnotation = "sentinel.io/gitbackup-last-sync-attempt"

func listGitBackups(ctx context.Context, store *storage.TypedStore) ([]namedYAML, error) {
	items, err := store.ListGitBackups(ctx)
	if err != nil {
		return nil, err
	}
	return dumpList(items,
		func(o *resource.GitBackup) string { return o.Metadata.Name },
		func(o *resource.GitBackup) {
			o.Status = resource.Status{}
			// LastSyncAttemptAnnotation changes on every real sync by
			// design -- if it were left in, dumping a GitBackup's own
			// current state (part of what every sync mirrors) would always
			// produce a diff against the previous dump, defeating the
			// IsClean() skip and committing forever even with zero actual
			// change to anything.
			delete(o.Metadata.Annotations, LastSyncAttemptAnnotation)
		})
}

func putGitBackup(ctx context.Context, store *storage.TypedStore, data []byte) error {
	var obj resource.GitBackup
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("decode GitBackup: %w", err)
	}
	return store.PutGitBackup(ctx, &obj)
}
