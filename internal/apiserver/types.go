package apiserver

import "github.com/saraganabavank/sentinel/internal/response"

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
	// RenderHint/StructuredData let the UI render a table/chart/metric-cards
	// view instead of plain text -- see internal/response.Visualizer. Both
	// are omitted for a knowledge query or any tool result it doesn't
	// recognize, so an older client reading only Answer/Tool/Masked/etc.
	// sees no change.
	RenderHint     string                   `json:"render_hint,omitempty"`
	StructuredData *response.StructuredData `json:"structured_data,omitempty"`
}
