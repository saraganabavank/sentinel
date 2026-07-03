package resource

type UserSpec struct {
	Roles []string `json:"roles,omitempty" yaml:"roles,omitempty"`
}

type User struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     UserSpec   `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *User) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *User) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *User) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *User) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
