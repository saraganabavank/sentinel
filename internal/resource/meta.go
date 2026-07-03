// Package resource contains the canonical Sentinel resource types: one file
// per kind (provider.go, datasource.go, tool.go, policy.go, secret.go,
// audit.go, user.go, role.go), sharing the TypeMeta/ObjectMeta/Status
// envelope defined here.
package resource

import "time"

type TypeMeta struct {
	APIVersion string `json:"apiVersion,omitempty" yaml:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty" yaml:"kind,omitempty"`
}

type ObjectMeta struct {
	Name        string            `json:"name,omitempty" yaml:"name,omitempty"`
	Namespace   string            `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Labels      map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
	// CreationTimestamp is set once on first apply and preserved on every
	// later apply (mirroring how Status is preserved) — it's what backs
	// `sentinelctl get`'s AGE column.
	CreationTimestamp time.Time `json:"creationTimestamp,omitempty" yaml:"creationTimestamp,omitempty"`
}

type ConditionStatus string

const (
	ConditionTrue    ConditionStatus = "True"
	ConditionFalse   ConditionStatus = "False"
	ConditionUnknown ConditionStatus = "Unknown"
)

type Phase string

const (
	PhasePending              Phase = "Pending"
	PhaseConnecting           Phase = "Connecting"
	PhaseReady                Phase = "Ready"
	PhaseAuthenticationFailed Phase = "AuthenticationFailed"
	PhasePolicyRejected       Phase = "PolicyRejected"
	PhaseDegraded             Phase = "Degraded"
)

type Condition struct {
	Type               string          `json:"type,omitempty" yaml:"type,omitempty"`
	Status             ConditionStatus `json:"status,omitempty" yaml:"status,omitempty"`
	Reason             string          `json:"reason,omitempty" yaml:"reason,omitempty"`
	Message            string          `json:"message,omitempty" yaml:"message,omitempty"`
	LastTransitionTime time.Time       `json:"lastTransitionTime,omitempty" yaml:"lastTransitionTime,omitempty"`
}

type Status struct {
	Phase      Phase       `json:"phase,omitempty" yaml:"phase,omitempty"`
	Conditions []Condition `json:"conditions,omitempty" yaml:"conditions,omitempty"`
}

type Object interface {
	GetTypeMeta() TypeMeta
	GetObjectMeta() ObjectMeta
	SetObjectMeta(ObjectMeta)
	Key() ObjectKey
}

type ObjectKey struct {
	Namespace string
	Name      string
}
