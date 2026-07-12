package pii

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	piiv1 "github.com/saraganabavank/sentinel/pkg/proto/pii/v1"
)

// MLEntity is one hit returned by an MLDetector: Start/End are byte offsets
// into the text that was submitted, matching Go's slicing convention (so
// callers can do text[Start:End] directly, the same as regexp's
// FindAllStringIndex).
type MLEntity struct {
	Text  string
	Label string
	Score float64
	Start int
	End   int
}

// MLDetector finds contextual entities (a person's name, a free-text
// address, ...) that no regex can express — the runtime counterpart to a
// PIIPolicy rule of Type RuleML. Detect is expected to be best-effort from
// the caller's perspective: internal/tokenizer treats any error here as
// "Layer 2 unavailable this request," logs it, and continues with Layer 1's
// result rather than failing the query.
type MLDetector interface {
	Detect(ctx context.Context, text string, labels []string) ([]MLEntity, error)
}

// GLiNERClient talks to the small Python gRPC sidecar in services/gliner
// (urchade/gliner_large-v2.1, served per pkg/proto/pii/v1/pii.proto) —
// GLiNER itself has no Go SDK, so this is a plain gRPC client, not a model
// runtime.
type GLiNERClient struct {
	conn    *grpc.ClientConn
	client  piiv1.PIIDetectorClient
	timeout time.Duration
}

// NewGLiNERClient builds a client for a GLiNER service at endpoint (a plain
// gRPC target, e.g. "127.0.0.1:9210" — no scheme). timeout bounds a single
// Detect call; a zero timeout falls back to 2s so a misconfigured value
// can't hang a request indefinitely. The connection is lazy (grpc.NewClient
// does not dial synchronously), so a service that's down at startup doesn't
// fail this call — it surfaces as a Detect-time error instead, which the
// tokenizer already treats as best-effort/fail-open.
func NewGLiNERClient(endpoint string, timeout time.Duration) (*GLiNERClient, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("gliner: dial %q: %w", endpoint, err)
	}
	return &GLiNERClient{conn: conn, client: piiv1.NewPIIDetectorClient(conn), timeout: timeout}, nil
}

// Close releases the underlying gRPC connection. Safe to call on a nil
// *GLiNERClient (a no-op), matching the other optional-resource Close
// methods runtime.App.Close tears down.
func (c *GLiNERClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *GLiNERClient) Detect(ctx context.Context, text string, labels []string) ([]MLEntity, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.client.Detect(ctx, &piiv1.DetectRequest{Text: text, Labels: labels})
	if err != nil {
		return nil, fmt.Errorf("gliner: detect: %w", err)
	}
	entities := make([]MLEntity, 0, len(resp.GetEntities()))
	for _, e := range resp.GetEntities() {
		entities = append(entities, MLEntity{
			Text:  e.GetText(),
			Label: e.GetLabel(),
			Score: e.GetScore(),
			Start: int(e.GetStart()),
			End:   int(e.GetEnd()),
		})
	}
	return entities, nil
}
