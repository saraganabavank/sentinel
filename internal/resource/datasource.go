package resource

const (
	// DataSourceTransportHTTP, DataSourceTransportStdio, and
	// DataSourceTransportSSE select how DatasourceController reaches an MCP
	// server when Spec.Type == "mcp". Non-MCP datasources (Transport unset)
	// keep the original plain TCP reachability check against Host.
	DataSourceTransportHTTP  = "http"
	DataSourceTransportStdio = "stdio"
	DataSourceTransportSSE   = "sse"
)

// DataSourceSpec describes an external system Sentinel's tools read from.
// For MCP servers (Type "mcp"), Transport/Endpoint/SecretRef describe how to
// reach and authenticate to it; Tools is populated by DatasourceController
// after the MCP tools/list discovery handshake, not supplied by the user.
type DataSourceSpec struct {
	Type      string `json:"type,omitempty" yaml:"type,omitempty"`
	Host      string `json:"host,omitempty" yaml:"host,omitempty"`
	Database  string `json:"database,omitempty" yaml:"database,omitempty"`
	SecretRef string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`

	Transport string   `json:"transport,omitempty" yaml:"transport,omitempty"`
	Endpoint  string   `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	Tools     []string `json:"tools,omitempty" yaml:"tools,omitempty"`
}

type DataSource struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta     `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     DataSourceSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status         `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *DataSource) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *DataSource) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *DataSource) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *DataSource) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
