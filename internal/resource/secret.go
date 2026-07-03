package resource

import "fmt"

const (
	SecretAuthTypeJWT    = "jwt"
	SecretAuthTypeOAuth  = "oauth"
	SecretAuthTypeMTLS   = "mtls"
	SecretAuthTypeAPIKey = "apikey"
	SecretAuthTypeBasic  = "basic"
)

// SecretSpec holds credential material for a provider, datasource, or MCP
// server. Data is the original free-form key/value store (still used by
// LLMProvider/DataSource secretRef resolution); AuthType plus the typed
// fields below are for MCP server credentials specifically, since those
// need a well-known shape (jwt/apikey token, mtls cert pair, or basic
// username/password) rather than arbitrary keys.
type SecretSpec struct {
	Description string            `json:"description,omitempty" yaml:"description,omitempty"`
	Data        map[string]string `json:"data,omitempty" yaml:"data,omitempty"`

	AuthType   string `json:"authType,omitempty" yaml:"authType,omitempty"`
	Token      string `json:"token,omitempty" yaml:"token,omitempty"`
	ClientCert string `json:"clientCert,omitempty" yaml:"clientCert,omitempty"`
	ClientKey  string `json:"clientKey,omitempty" yaml:"clientKey,omitempty"`
	Username   string `json:"username,omitempty" yaml:"username,omitempty"`
	Password   string `json:"password,omitempty" yaml:"password,omitempty"`
}

// String redacts every credential-bearing field so a stray fmt.Println,
// %v format verb, or zap.Any(...) call can never leak secret material into
// logs. ClientCert is not redacted since a client certificate is not itself
// secret (only ClientKey, its private key, is); Data's values are redacted
// too since it can hold an equivalent raw apiKey/token under an arbitrary key.
func (s SecretSpec) String() string {
	redactedData := make(map[string]string, len(s.Data))
	for key := range s.Data {
		redactedData[key] = "[REDACTED]"
	}
	token, clientKey, password := "", "", ""
	if s.Token != "" {
		token = "[REDACTED]"
	}
	if s.ClientKey != "" {
		clientKey = "[REDACTED]"
	}
	if s.Password != "" {
		password = "[REDACTED]"
	}
	return fmt.Sprintf(
		"SecretSpec{Description:%q, Data:%v, AuthType:%q, Token:%q, ClientCert:%q, ClientKey:%q, Username:%q, Password:%q}",
		s.Description, redactedData, s.AuthType, token, s.ClientCert, clientKey, s.Username, password,
	)
}

type Secret struct {
	TypeMeta `json:",inline" yaml:",inline"`
	Metadata ObjectMeta `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Spec     SecretSpec `json:"spec,omitempty" yaml:"spec,omitempty"`
	Status   Status     `json:"status,omitempty" yaml:"status,omitempty"`
}

func (r *Secret) GetTypeMeta() TypeMeta         { return r.TypeMeta }
func (r *Secret) GetObjectMeta() ObjectMeta     { return r.Metadata }
func (r *Secret) SetObjectMeta(meta ObjectMeta) { r.Metadata = meta }
func (r *Secret) Key() ObjectKey {
	return ObjectKey{Name: r.Metadata.Name, Namespace: r.Metadata.Namespace}
}
