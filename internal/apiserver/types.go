package apiserver

type AskRequest struct {
	Prompt   string `json:"prompt"`
	Provider string `json:"provider,omitempty"`
}

type AskResponse struct {
	Answer    string         `json:"answer"`
	Tool      string         `json:"tool"`
	Masked    bool           `json:"masked"`
	AuditID   string         `json:"auditId"`
	LatencyMS int64          `json:"latencyMs"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}
