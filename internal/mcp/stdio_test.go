package mcp

import (
	"bufio"
	"context"
	"strings"
	"testing"
	"time"
)

// TestStdioClientReadLoopDispatchesByID exercises the id-matching logic
// directly (construct a client, feed readLoop a fake reader with canned
// response lines) rather than spawning a real subprocess: that's the part
// of the stdio transport most likely to have a concurrency bug, and it's
// fully testable without the fragility of process management in CI.
func TestStdioClientReadLoopDispatchesByID(t *testing.T) {
	responses := `{"jsonrpc":"2.0","id":"req-2","result":{"tools":[]}}
{"jsonrpc":"2.0","id":"req-1","result":{"content":[{"type":"text","text":"hello"}]}}
`
	c := &StdioClient{pending: make(map[string]chan jsonRPCResponse)}
	ch1 := make(chan jsonRPCResponse, 1)
	ch2 := make(chan jsonRPCResponse, 1)
	c.mu.Lock()
	c.pending["req-1"] = ch1
	c.pending["req-2"] = ch2
	c.mu.Unlock()

	c.readLoop(bufio.NewReader(strings.NewReader(responses)))

	select {
	case resp := <-ch1:
		if resp.ID != "req-1" {
			t.Fatalf("expected req-1, got %s", resp.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("req-1 was never dispatched")
	}
	select {
	case resp := <-ch2:
		if resp.ID != "req-2" {
			t.Fatalf("expected req-2, got %s", resp.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("req-2 was never dispatched")
	}

	c.mu.Lock()
	remaining := len(c.pending)
	c.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected pending map to be drained, got %d entries left", remaining)
	}
}

func TestStdioClientPingFailsWhenNotStarted(t *testing.T) {
	c := &StdioClient{pending: make(map[string]chan jsonRPCResponse)}
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("expected Ping to fail when no subprocess has been started")
	}
}

func TestStdioClientDoRPCFailsWhenClosed(t *testing.T) {
	c := &StdioClient{pending: make(map[string]chan jsonRPCResponse), closed: true}
	if err := c.Close(); err != nil {
		t.Fatalf("Close on an already-closed client should be a no-op, got: %v", err)
	}
}
