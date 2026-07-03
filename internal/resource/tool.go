package resource

type ToolSpec struct {
	Datasource  string `json:"datasource,omitempty" yaml:"datasource,omitempty"`
	Permission  string `json:"permission,omitempty" yaml:"permission,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

type Tool struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     ToolSpec   `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *Tool) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *Tool) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *Tool) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *Tool) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
