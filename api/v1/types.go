package v1

import "time"

// TODO: keep these shapes aligned with the public Sentinel resource schema.

type TypeMeta struct {
	APIVersion string `json:"apiVersion,omitempty" yaml:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty" yaml:"kind,omitempty"`
}

type ObjectMeta struct {
	Name        string            `json:"name,omitempty" yaml:"name,omitempty"`
	Namespace   string            `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Labels      map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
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

type LLMProviderSpec struct {
	Provider  string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model     string `json:"model,omitempty" yaml:"model,omitempty"`
	Endpoint  string `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	SecretRef string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
}

type LLMProvider struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta      `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     LLMProviderSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status          `json:"status,omitempty" yaml:"status,omitempty"`
}

type DataSourceSpec struct {
	Type      string `json:"type,omitempty" yaml:"type,omitempty"`
	Host      string `json:"host,omitempty" yaml:"host,omitempty"`
	Database  string `json:"database,omitempty" yaml:"database,omitempty"`
	SecretRef string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
}

type DataSource struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta     `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     DataSourceSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status         `json:"status,omitempty" yaml:"status,omitempty"`
}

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

type PolicySpec struct {
	Role         string   `json:"role,omitempty" yaml:"role,omitempty"`
	AllowedTools []string `json:"allowedTools,omitempty" yaml:"allowedTools,omitempty"`
	DeniedTools  []string `json:"deniedTools,omitempty" yaml:"deniedTools,omitempty"`
}

type Policy struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     PolicySpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

type SecretSpec struct {
	Description string            `json:"description,omitempty" yaml:"description,omitempty"`
	Data        map[string]string `json:"data,omitempty" yaml:"data,omitempty"`
}

type Secret struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     SecretSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

type UserSpec struct {
	Roles []string `json:"roles,omitempty" yaml:"roles,omitempty"`
}

type User struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     UserSpec   `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

type RoleSpec struct {
	Permissions []string `json:"permissions,omitempty" yaml:"permissions,omitempty"`
}

type Role struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     RoleSpec   `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}
