package resource

// DataSourceAccess scopes tool permissions to one specific datasource: two
// different MCP servers can expose tools with the same name (e.g. both
// bankA-payment-mcp and bankB-payment-mcp might have a search_transactions
// tool), so which tools a role may call has to be per-datasource, not global.
type DataSourceAccess struct {
	Name         string   `json:"name" yaml:"name"`
	AllowedTools []string `json:"allowedTools" yaml:"allowedTools"`
	DeniedTools  []string `json:"deniedTools" yaml:"deniedTools"`
}

type PolicySpec struct {
	Role               string             `json:"role" yaml:"role"`
	AllowedDataSources []DataSourceAccess `json:"allowedDataSources" yaml:"allowedDataSources"`
}

type Policy struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     PolicySpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *Policy) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *Policy) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *Policy) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *Policy) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
