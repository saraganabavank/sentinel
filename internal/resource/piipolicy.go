package resource

// PIIRule declares one sensitive-data pattern and what to do when it's
// found, the wire form of pii.Rule — see internal/pii's package doc for how
// Action applies only on the output (masking) side, not the input
// (tokenization) side. Type is "regex", "regex+luhn" (the latter for
// card-shaped numbers, rejecting anything that fails the Luhn checksum), or
// "ml" — the latter has no Pattern; Label is the entity type (e.g.
// "person", "address") requested from the configured MLDetector
// (urchade/gliner_large-v2.1 via services/gliner) at query time, and
// MinScore is the confidence floor a hit must clear (defaults to
// pii.DefaultMLMinScore when zero). "ml" rules only ever apply on the input
// (tokenizer) side — masking's dynamic-rule loop skips any rule with no
// Pattern.
type PIIRule struct {
	Name        string  `json:"name" yaml:"name"`
	Type        string  `json:"type" yaml:"type"`
	Pattern     string  `json:"pattern,omitempty" yaml:"pattern,omitempty"`
	Label       string  `json:"label,omitempty" yaml:"label,omitempty"`
	MinScore    float64 `json:"minScore,omitempty" yaml:"minScore,omitempty"`
	Action      string  `json:"action" yaml:"action"`
	MaskChar    string  `json:"maskChar,omitempty" yaml:"maskChar,omitempty"`
	PreserveEnd int     `json:"preserveEnd,omitempty" yaml:"preserveEnd,omitempty"`
}

type PIIPolicySpec struct {
	// Domain is descriptive only (e.g. "finance", "healthcare") — it labels
	// which compliance profile a policy came from, it doesn't scope
	// enforcement to a tenant; every Ready PIIPolicy's rules are merged into
	// one active set.
	Domain string    `json:"domain,omitempty" yaml:"domain,omitempty"`
	Rules  []PIIRule `json:"rules" yaml:"rules"`
}

type PIIPolicy struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta    `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     PIIPolicySpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status        `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *PIIPolicy) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *PIIPolicy) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *PIIPolicy) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *PIIPolicy) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
