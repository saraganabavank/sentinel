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
