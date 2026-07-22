package resource

// GitBackupSpec configures periodic, event-driven YAML dumps of every other
// resource Kind (LLMProvider/DataSource/Policy/PIIPolicy/ServiceAccount/
// PolicyBinding, plus this GitBackup resource itself) into a git repo, and
// -- only at server bootstrap, gated on no GitBackup resources existing yet
// (see internal/gitbackup.RestoreIfEmpty and the --git-backup.* flags) --
// restoring from that repo when the server comes up empty. The controller
// (internal/controllers.GitBackupController) reacts to live resource
// changes plus a periodic safety net; it never merges -- Sentinel's etcd is
// always the source of truth, and a push always overwrites the remote's
// history for the configured Path.
type GitBackupSpec struct {
	RepoURL string `json:"repoUrl" yaml:"repoUrl"`
	// Branch defaults to "main".
	Branch string `json:"branch,omitempty" yaml:"branch,omitempty"`
	// Path is a subdirectory within the repo dumps are written under;
	// empty means the repo root.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
	// SecretRef names a Secret whose Data["token"] is used as an HTTP
	// Basic Auth password (username "x-access-token", the GitHub/GitLab
	// PAT convention) for clone/fetch/push. Empty means an unauthenticated
	// connection (a public repo, or a local file:// remote for testing).
	SecretRef string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
	// SyncIntervalSeconds is the minimum interval between two actual
	// network round-trips (fetch+push) -- a rate-limit floor, not a forced
	// cadence: reconciliation runs far more often than this via the
	// event-driven trigger and the controller's own periodic resync, but
	// only actually contacts the remote this often. Defaults to 300 (5
	// minutes) when zero.
	SyncIntervalSeconds int `json:"syncIntervalSeconds,omitempty" yaml:"syncIntervalSeconds,omitempty"`
	// IncludeSecrets defaults to true (nil is treated as true -- see
	// IncludeSecretsOrDefault): restore is then fully self-contained, but
	// every LLMProvider/DataSource/git-token credential ends up in the
	// backup repo's git history permanently, even after later deletion
	// from the working tree. Set explicitly to false to exclude Secret
	// resources from the dump if that repo's access control/retention
	// policy isn't something you've reviewed and accepted.
	IncludeSecrets *bool `json:"includeSecrets,omitempty" yaml:"includeSecrets,omitempty"`
	// CommitAuthorName/Email default to "sentinel-gitbackup"/
	// "gitbackup@sentinel.local" when empty.
	CommitAuthorName  string `json:"commitAuthorName,omitempty" yaml:"commitAuthorName,omitempty"`
	CommitAuthorEmail string `json:"commitAuthorEmail,omitempty" yaml:"commitAuthorEmail,omitempty"`
}

// IncludeSecretsOrDefault resolves the *bool tri-state: nil (field omitted)
// defaults to true, matching the documented default on IncludeSecrets.
func (s GitBackupSpec) IncludeSecretsOrDefault() bool {
	if s.IncludeSecrets == nil {
		return true
	}
	return *s.IncludeSecrets
}

type GitBackup struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta    `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     GitBackupSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status        `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *GitBackup) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *GitBackup) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *GitBackup) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *GitBackup) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
