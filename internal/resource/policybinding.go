package resource

// PolicyBindingSpec is the Kubernetes-RoleBinding equivalent: it ties a
// ServiceAccount (an identity) to a Policy (a name + AllowedDataSources/
// AllowedTools permission set -- Policy already plays the Role part, see
// PolicySpec). rbac.MemoryAuthorizer resolves PolicyBindings live on every
// request rather than trusting a JWT's embedded Roles claim, so deleting a
// PolicyBinding revokes access immediately.
type PolicyBindingSpec struct {
	ServiceAccount string `json:"serviceAccount" yaml:"serviceAccount"`
	Policy         string `json:"policy" yaml:"policy"`
}

type PolicyBinding struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta        `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     PolicyBindingSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status            `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *PolicyBinding) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *PolicyBinding) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *PolicyBinding) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *PolicyBinding) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
