// Package vault implements Sentinel's Token Vault: a request-scoped,
// in-memory store that maps UUID tokens to the real sensitive values they
// stand in for. A Vault is created once per grounded/hybrid request,
// attached to the request's context.Context, and purged (via a deferred
// call registered at creation, so it runs even on panic) when the request
// ends. Real values are never written to etcd, NATS, a log, or any other
// place that could outlive the request — the entire point of tokenization
// is that they exist only here, only for one request's duration.
package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sync"

	"github.com/google/uuid"
)

// TokenPattern matches Sentinel's token format: {ENTITY_TYPE}-{uuid}, e.g.
// ACCT-a1b2c3d4-e5f6-7890-abcd-ef1234567890. uuid.NewString (used by
// Tokenize) draws from crypto/rand, never math/rand.
var TokenPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsToken reports whether s has the shape of a vault token. It does not
// check whether the token is actually present in any vault.
func IsToken(s string) bool {
	return TokenPattern.MatchString(s)
}

// Vault maps tokens to real values for the lifetime of one request.
//
// Real plaintext values live only in the `tokens` map, keyed by token, as
// []byte rather than string: Go strings are immutable, so "overwriting" a
// string map value only rebinds the map slot to a new string object — it
// does not scrub the original backing bytes, which may still be reachable
// until the GC gets around to collecting them. A []byte can genuinely be
// zeroed in place, which is what Purge does. The idempotency index is
// keyed by a sha256 of (entityType + value) rather than the value itself,
// so no plaintext ever sits in a Go map *key* either — map keys can only be
// removed, never zeroed.
type Vault struct {
	mu     sync.RWMutex
	tokens map[string][]byte // token -> real value (the only place plaintext lives)
	index  map[string]string // sha256(entityType + "\x00" + value) hex -> token, for idempotency
	used   []string          // tokens successfully Detokenize'd, in order, de-duplicated
	usedOK map[string]bool
	purged bool
}

// New creates an empty, unpurged Vault.
func New() *Vault {
	return &Vault{
		tokens: make(map[string][]byte),
		index:  make(map[string]string),
		usedOK: make(map[string]bool),
	}
}

// Tokenize returns a token for value, generating a new one on first sight
// and returning the same token on every subsequent call with the same
// entityType+value in this vault (idempotency) — so the same account
// number appearing twice in one query maps to one token, not two.
func (v *Vault) Tokenize(entityType, value string) (string, error) {
	if value == "" {
		return "", errors.New("vault: cannot tokenize an empty value")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.purged {
		return "", errors.New("vault: cannot tokenize, vault has already been purged")
	}
	sum := sha256.Sum256([]byte(entityType + "\x00" + value))
	key := hex.EncodeToString(sum[:])
	if token, ok := v.index[key]; ok {
		return token, nil
	}
	token := entityType + "-" + uuid.NewString()
	v.tokens[token] = []byte(value)
	v.index[key] = token
	return token, nil
}

// Detokenize returns the real value for token. Errors reference only the
// token itself, never a real value — there is no real value to reference
// when the token isn't found, and none should ever appear in an error
// message even when it is.
func (v *Vault) Detokenize(token string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.purged {
		return "", fmt.Errorf("vault: detokenization failed for token %q: vault has been purged", token)
	}
	real, ok := v.tokens[token]
	if !ok {
		return "", fmt.Errorf("vault: detokenization failed for token %q: not found", token)
	}
	if !v.usedOK[token] {
		v.usedOK[token] = true
		v.used = append(v.used, token)
	}
	return string(real), nil
}

// tokenSubstringPattern is TokenPattern without the ^...$ anchors, for
// finding token-shaped substrings embedded inside a larger string (an LLM's
// generated narrative, which may echo a token back verbatim since it only
// ever saw tokenized data) — as opposed to IsToken's whole-string check.
var tokenSubstringPattern = regexp.MustCompile(`[A-Z][A-Z0-9_]*-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// DetokenizeText replaces every token-shaped substring in text with its
// real value from v. A substring that merely looks like a token but isn't
// one this vault issued (Detokenize returns an error) is left exactly as
// it appeared — this is a best-effort pass over free text, not a strict
// decode, since the text may be arbitrary LLM output.
func (v *Vault) DetokenizeText(text string) string {
	return tokenSubstringPattern.ReplaceAllStringFunc(text, func(tok string) string {
		real, err := v.Detokenize(tok)
		if err != nil {
			return tok
		}
		return real
	})
}

// Purge destroys every real value held by the vault: each one is zeroed in
// place before its map entry is deleted, so no plaintext is left sitting in
// memory waiting for the GC to reclaim it. Safe to call more than once (and
// meant to be — it's registered as a defer, which only runs once per call
// site, but Purge itself is idempotent for callers that also purge
// explicitly on an error path). After Purge, Tokenize and Detokenize both
// fail — real values no longer exist anywhere in the vault.
func (v *Vault) Purge() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.purged {
		return
	}
	for token, real := range v.tokens {
		for i := range real {
			real[i] = 0
		}
		delete(v.tokens, token)
	}
	for key := range v.index {
		delete(v.index, key)
	}
	v.purged = true
}

// Purged reports whether Purge has already run.
func (v *Vault) Purged() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.purged
}

// Count returns the number of distinct entities currently tokenized.
func (v *Vault) Count() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.tokens)
}

// UsedTokens returns the token IDs (never real values) that have been
// successfully Detokenize'd so far, in first-use order — safe to log or
// write to an audit record as-is.
func (v *Vault) UsedTokens() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, len(v.used))
	copy(out, v.used)
	return out
}

type ctxKey struct{}

// WithVault attaches v to ctx so downstream components (the planner, the
// Sentinel MCP Server gateway) can reach it without it being threaded
// through every function signature explicitly.
func WithVault(ctx context.Context, v *Vault) context.Context {
	return context.WithValue(ctx, ctxKey{}, v)
}

// FromContext retrieves the Vault attached by WithVault, if any.
func FromContext(ctx context.Context) (*Vault, bool) {
	v, ok := ctx.Value(ctxKey{}).(*Vault)
	return v, ok
}
