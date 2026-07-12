package resource

// ServiceAccountSpec deliberately carries no roles -- unlike a JWT's
// embedded Roles claim, a ServiceAccount's access is determined by which
// PolicyBinding resources reference it (see PolicyBindingSpec), resolved
// live on every request (rbac.MemoryAuthorizer), not baked in at creation
// time. That's the whole point of the binding model: revoking access means
// deleting a PolicyBinding, not waiting for a token to expire.
type ServiceAccountSpec struct {
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

type ServiceAccount struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta         `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     ServiceAccountSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status             `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *ServiceAccount) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *ServiceAccount) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *ServiceAccount) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *ServiceAccount) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
