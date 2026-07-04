package resource

type AuditRecordSpec struct {
	Tenant    string         `json:"tenant,omitempty" yaml:"tenant,omitempty"`
	Date      string         `json:"date,omitempty" yaml:"date,omitempty"`
	Timestamp string         `json:"timestamp,omitempty" yaml:"timestamp,omitempty"`
	Action    string         `json:"action,omitempty" yaml:"action,omitempty"`
	User      string         `json:"user,omitempty" yaml:"user,omitempty"`
	Role      string         `json:"role,omitempty" yaml:"role,omitempty"`
	Tool      string         `json:"tool,omitempty" yaml:"tool,omitempty"`
	Status    string         `json:"status,omitempty" yaml:"status,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`

	// QueryType/ClassifiedBy/ClassifyConfidence/ClassifyReasoning record the
	// classifier.ClassificationResult for this request; MCPSource is which
	// datasource a tool call was routed to (empty for native tools);
	// DenialReason is set only when Status is "denied".
	QueryType          string `json:"queryType,omitempty" yaml:"queryType,omitempty"`
	ClassifiedBy       string `json:"classifiedBy,omitempty" yaml:"classifiedBy,omitempty"`
	ClassifyConfidence string `json:"classifyConfidence,omitempty" yaml:"classifyConfidence,omitempty"`
	ClassifyReasoning  string `json:"classifyReasoning,omitempty" yaml:"classifyReasoning,omitempty"`
	MCPSource          string `json:"mcpSource,omitempty" yaml:"mcpSource,omitempty"`
	DenialReason       string `json:"denialReason,omitempty" yaml:"denialReason,omitempty"`

	// TokenizedQuery/EntitiesTokenized/TokensUsed/VaultPurged record the
	// Tokenization Gateway's activity for grounded/hybrid queries: the
	// tokenized query is stored here — NEVER the raw one — TokensUsed holds
	// only token IDs — NEVER real values — and VaultPurged confirms the
	// request-scoped Vault was destroyed. All four are empty/zero for a
	// knowledge query, which never creates a Vault at all.
	TokenizedQuery    string   `json:"tokenizedQuery,omitempty" yaml:"tokenizedQuery,omitempty"`
	EntitiesTokenized int      `json:"entitiesTokenized,omitempty" yaml:"entitiesTokenized,omitempty"`
	TokensUsed        []string `json:"tokensUsed,omitempty" yaml:"tokensUsed,omitempty"`
	VaultPurged       bool     `json:"vaultPurged,omitempty" yaml:"vaultPurged,omitempty"`
}

type AuditRecord struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta      `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     AuditRecordSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status          `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *AuditRecord) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *AuditRecord) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *AuditRecord) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *AuditRecord) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
