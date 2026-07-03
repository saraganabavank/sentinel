package resource

type RoleSpec struct {
	Permissions []string `json:"permissions,omitempty" yaml:"permissions,omitempty"`
}

type Role struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     RoleSpec   `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *Role) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *Role) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *Role) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *Role) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
