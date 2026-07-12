package dataplane

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/saraganabavank/sentinel/internal/vault"
)

// fakeExecutor records the params it was actually called with, so tests can
// assert on what the "data provider" received.
type fakeExecutor struct {
	lastReq ExecuteRequest
	called  bool
	result  []byte
	err     error
}

func (f *fakeExecutor) Execute(ctx context.Context, req ExecuteRequest) ([]byte, error) {
	f.called = true
	f.lastReq = req
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func TestSentinelMCPServerDetokenizesArgsBeforeCallingExecutor(t *testing.T) {
	v := vault.New()
	token, err := v.Tokenize("ACCT", "1234567890")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	inner := &fakeExecutor{result: []byte(`{"status":"ok"}`)}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	_, err = gw.Execute(ctx, ExecuteRequest{
		Role:   "support",
		Tool:   "search_transactions",
		Params: map[string]any{"account_id": token, "status": "failed"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !inner.called {
		t.Fatal("expected the inner executor to be called")
	}
	if inner.lastReq.Params["account_id"] != "1234567890" {
		t.Fatalf("expected the data provider to receive the real account number, got %v", inner.lastReq.Params["account_id"])
	}
	if inner.lastReq.Params["status"] != "failed" {
		t.Fatalf("expected non-token args to pass through unchanged, got %v", inner.lastReq.Params["status"])
	}
}

// Masking itself is intentionally NOT this component's job — it stays in
// ResponseBuilder, which special-cases the native tool result shape to
// preserve the last 4 digits of an account number ("****1234"). Masking
// here too would feed ResponseBuilder already-redacted values and silently
// degrade that formatting (an actual regression this design surfaced
// against TestAskFlow). This test documents that the raw (unmasked) result
// passes through the gateway unchanged — masking is the caller's job.
func TestSentinelMCPServerDoesNotMaskItsOwnRawResult(t *testing.T) {
	v := vault.New()
	inner := &fakeExecutor{result: []byte(`{"account_number":"1234567890","ssn":"123-45-6789"}`)}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	result, err := gw.Execute(ctx, ExecuteRequest{Role: "support", Params: map[string]any{}})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(string(result), "1234567890") {
		t.Fatalf("expected the raw result to pass through unmasked (masking happens downstream in ResponseBuilder), got: %s", result)
	}
}

func TestSentinelMCPServerPurgedVaultReturnsErrorImmediately(t *testing.T) {
	v := vault.New()
	token, _ := v.Tokenize("ACCT", "1234567890")
	v.Purge()

	inner := &fakeExecutor{result: []byte(`{}`)}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	_, err := gw.Execute(ctx, ExecuteRequest{Params: map[string]any{"account_id": token}})
	if err == nil {
		t.Fatal("expected an error when the vault was already purged")
	}
	if inner.called {
		t.Fatal("expected the inner executor to never be called once the vault is purged")
	}
}

func TestSentinelMCPServerUnknownTokenErrorReferencesTokenOnly(t *testing.T) {
	v := vault.New()
	inner := &fakeExecutor{result: []byte(`{}`)}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	_, err := gw.Execute(ctx, ExecuteRequest{Params: map[string]any{"account_id": "ACCT-00000000-0000-0000-0000-000000000000"}})
	if err == nil {
		t.Fatal("expected an error for an unresolvable token")
	}
	if !strings.Contains(err.Error(), "ACCT-00000000-0000-0000-0000-000000000000") {
		t.Fatalf("expected the error to reference the token, got: %v", err)
	}
}

func TestSentinelMCPServerTokensUsedTrackedByVault(t *testing.T) {
	v := vault.New()
	token, _ := v.Tokenize("ACCT", "1234567890")
	inner := &fakeExecutor{result: []byte(`{}`)}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	if _, err := gw.Execute(ctx, ExecuteRequest{Params: map[string]any{"account_id": token}}); err != nil {
		t.Fatalf("execute: %v", err)
	}
	used := v.UsedTokens()
	if len(used) != 1 || used[0] != token {
		t.Fatalf("expected UsedTokens to record exactly [%s], got %v", token, used)
	}
	for _, u := range used {
		if strings.Contains(u, "1234567890") {
			t.Fatal("UsedTokens must contain token IDs only, never real values")
		}
	}
}

func TestSentinelMCPServerNoVaultInContextPassesThrough(t *testing.T) {
	inner := &fakeExecutor{result: []byte(`{"ok":true}`)}
	gw := NewSentinelMCPServer(inner)

	result, err := gw.Execute(context.Background(), ExecuteRequest{Params: map[string]any{"status": "failed"}})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !inner.called || inner.lastReq.Params["status"] != "failed" {
		t.Fatal("expected passthrough behavior when no vault is attached")
	}
	if string(result) != `{"ok":true}` {
		t.Fatalf("expected the raw result to pass through unmasked/unmodified, got: %s", result)
	}
}

func TestSentinelMCPServerExecutorErrorPropagates(t *testing.T) {
	v := vault.New()
	inner := &fakeExecutor{err: errors.New("mcp server unreachable")}
	gw := NewSentinelMCPServer(inner)

	ctx := vault.WithVault(context.Background(), v)
	_, err := gw.Execute(ctx, ExecuteRequest{Params: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("expected the underlying executor error to propagate, got: %v", err)
	}
}
