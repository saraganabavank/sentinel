package pii

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	piiv1 "github.com/saraganabavank/sentinel/pkg/proto/pii/v1"
)

// fakePIIDetectorServer is a scripted in-process gRPC server implementing
// piiv1.PIIDetectorServer, so GLiNERClient can be exercised against a real
// gRPC round trip without a real GLiNER process.
type fakePIIDetectorServer struct {
	piiv1.UnimplementedPIIDetectorServer
	response *piiv1.DetectResponse
	err      error
	gotReq   *piiv1.DetectRequest
	delay    time.Duration
}

func (f *fakePIIDetectorServer) Detect(ctx context.Context, req *piiv1.DetectRequest) (*piiv1.DetectResponse, error) {
	f.gotReq = req
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.response, nil
}

// newTestGLiNERClient starts fake on an in-memory bufconn listener and
// returns a GLiNERClient dialed against it, along with a cleanup func.
func newTestGLiNERClient(t *testing.T, fake *fakePIIDetectorServer, timeout time.Duration) *GLiNERClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	piiv1.RegisterPIIDetectorServer(server, fake)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if timeout <= 0 {
		timeout = time.Second
	}
	return &GLiNERClient{conn: conn, client: piiv1.NewPIIDetectorClient(conn), timeout: timeout}
}

func TestGLiNERClientDetectParsesEntities(t *testing.T) {
	fake := &fakePIIDetectorServer{response: &piiv1.DetectResponse{
		Entities: []*piiv1.Entity{{Text: "Ravi Kumar", Label: "person", Score: 0.98, Start: 0, End: 10}},
	}}
	client := newTestGLiNERClient(t, fake, time.Second)

	entities, err := client.Detect(context.Background(), "Ravi Kumar lives in Chennai", []string{"person"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entities) != 1 || entities[0].Text != "Ravi Kumar" || entities[0].Label != "person" || entities[0].Score != 0.98 {
		t.Fatalf("unexpected entities: %+v", entities)
	}
	if fake.gotReq.Text != "Ravi Kumar lives in Chennai" || len(fake.gotReq.Labels) != 1 || fake.gotReq.Labels[0] != "person" {
		t.Fatalf("unexpected request seen by server: %+v", fake.gotReq)
	}
}

func TestGLiNERClientDetectReturnsErrorOnServerError(t *testing.T) {
	fake := &fakePIIDetectorServer{err: errors.New("model not loaded")}
	client := newTestGLiNERClient(t, fake, time.Second)

	if _, err := client.Detect(context.Background(), "text", []string{"person"}); err == nil {
		t.Fatal("expected an error when the server RPC fails")
	}
}

func TestGLiNERClientDetectTimesOut(t *testing.T) {
	fake := &fakePIIDetectorServer{response: &piiv1.DetectResponse{}, delay: 50 * time.Millisecond}
	client := newTestGLiNERClient(t, fake, 5*time.Millisecond)

	if _, err := client.Detect(context.Background(), "text", []string{"person"}); err == nil {
		t.Fatal("expected a timeout error")
	}
}

func TestGLiNERClientDetectSkipsCallWithNoLabels(t *testing.T) {
	fake := &fakePIIDetectorServer{}
	client := newTestGLiNERClient(t, fake, time.Second)

	entities, err := client.Detect(context.Background(), "text", nil)
	if err != nil {
		t.Fatalf("expected no error (and no RPC at all) with zero labels, got %v", err)
	}
	if entities != nil {
		t.Fatalf("expected nil entities, got %+v", entities)
	}
	if fake.gotReq != nil {
		t.Fatal("expected the server to never be called with zero labels")
	}
}

func TestGLiNERClientCloseIsSafeOnNil(t *testing.T) {
	var client *GLiNERClient
	if err := client.Close(); err != nil {
		t.Fatalf("expected Close on a nil client to be a no-op, got %v", err)
	}
}
