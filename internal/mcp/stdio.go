package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"

	"github.com/google/uuid"
)

// StdioClient launches an MCP server binary as a subprocess and speaks
// newline-delimited JSON-RPC 2.0 over its stdin/stdout — for
// DataSourceTransportStdio. One goroutine reads every response line and
// dispatches it to the pending call matching its id; if the subprocess
// exits unexpectedly (not via Close), it's restarted automatically.
type StdioClient struct {
	command string
	args    []string

	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	pending map[string]chan jsonRPCResponse
	closed  bool
}

func NewStdioClient(command string, args []string) (*StdioClient, error) {
	c := &StdioClient{command: command, args: args, pending: make(map[string]chan jsonRPCResponse)}
	if err := c.start(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *StdioClient) start() error {
	cmd := exec.Command(c.command, c.args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open mcp subprocess stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open mcp subprocess stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mcp subprocess: %w", err)
	}
	c.mu.Lock()
	c.cmd = cmd
	c.stdin = stdin
	c.mu.Unlock()
	reader := bufio.NewReader(stdout)
	go c.readLoop(reader)
	go c.watchProcess(cmd)
	return nil
}

func (c *StdioClient) readLoop(reader *bufio.Reader) {
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var resp jsonRPCResponse
			if err := json.Unmarshal(line, &resp); err == nil {
				c.mu.Lock()
				ch, ok := c.pending[resp.ID]
				if ok {
					delete(c.pending, resp.ID)
				}
				c.mu.Unlock()
				if ok {
					ch <- resp
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (c *StdioClient) watchProcess(cmd *exec.Cmd) {
	_ = cmd.Wait()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	// Unexpected exit: restart. Any calls in flight against the old
	// process fail via their pending channel never being fulfilled (the
	// caller's ctx deadline surfaces that), which is the caller's signal
	// to retry against the now-restarted process.
	_ = c.start()
}

func (c *StdioClient) doRPC(ctx context.Context, method string, params any, out any) error {
	id := uuid.NewString()
	body, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return err
	}
	body = append(body, '\n')

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("mcp stdio client is closed")
	}
	ch := make(chan jsonRPCResponse, 1)
	c.pending[id] = ch
	stdin := c.stdin
	c.mu.Unlock()

	if _, err := stdin.Write(body); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("write mcp request: %w", err)
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return fmt.Errorf("mcp error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

func (c *StdioClient) Discover(ctx context.Context) ([]MCPTool, error) {
	var result toolListResult
	if err := c.doRPC(ctx, "tools/list", map[string]any{}, &result); err != nil {
		return nil, err
	}
	return decodeTools(result), nil
}

func (c *StdioClient) Call(ctx context.Context, req MCPCallRequest) (MCPCallResponse, error) {
	params := toolCallParams{
		Name:      req.ToolName,
		Arguments: req.Arguments,
		Sentinel:  sentinelMeta{TenantID: req.TenantID, UserID: req.UserID, RequestID: req.RequestID},
	}
	var result toolCallResult
	if err := c.doRPC(ctx, "tools/call", params, &result); err != nil {
		return MCPCallResponse{IsError: true, Error: err.Error()}, err
	}
	resultBytes := decodeCallResult(result)
	if result.IsError {
		msg := string(resultBytes)
		return MCPCallResponse{IsError: true, Error: msg}, fmt.Errorf("mcp tool %q returned an error: %s", req.ToolName, msg)
	}
	return MCPCallResponse{Result: resultBytes}, nil
}

// Ping checks process liveness directly (signal 0 is the standard POSIX
// idiom for "does this process exist") rather than a JSON-RPC round trip:
// an unresponsive stdio server that never replies to an unrecognized method
// would otherwise hang Ping until the context deadline.
func (c *StdioClient) Ping(ctx context.Context) error {
	c.mu.Lock()
	closed := c.closed
	cmd := c.cmd
	c.mu.Unlock()
	if closed || cmd == nil || cmd.Process == nil {
		return errors.New("mcp stdio subprocess is not running")
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		return fmt.Errorf("mcp stdio subprocess is not responding: %w", err)
	}
	return nil
}

func (c *StdioClient) Close() error {
	c.mu.Lock()
	c.closed = true
	cmd := c.cmd
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		return cmd.Process.Kill()
	}
	return nil
}

var _ MCPClient = (*StdioClient)(nil)
