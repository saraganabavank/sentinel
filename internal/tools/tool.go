package tools

import "context"

// Tool is the runtime plugin interface for Sentinel execution.

type ToolParameter struct {
	Name        string
	Type        string
	Required    bool
	Description string
}

type Tool interface {
	Name() string
	Description() string
	Parameters() []ToolParameter
	Execute(ctx context.Context, params map[string]any) ([]byte, error)
}

type Registry interface {
	Register(tool Tool) error
	Get(name string) (Tool, bool)
	List() []Tool
}
