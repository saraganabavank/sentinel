package vault

import (
	"strings"
	"sync"
	"testing"
)

func TestTokenizeIdempotent(t *testing.T) {
	v := New()
	t1, err := v.Tokenize("ACCT", "1234567890")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	t2, err := v.Tokenize("ACCT", "1234567890")
	if err != nil {
		t.Fatalf("tokenize again: %v", err)
	}
	if t1 != t2 {
		t.Fatalf("expected the same token both times, got %q and %q", t1, t2)
	}
	if v.Count() != 1 {
		t.Fatalf("expected exactly one distinct entity, got %d", v.Count())
	}
}

func TestTokenizeDifferentValuesGetDifferentTokens(t *testing.T) {
	v := New()
	t1, _ := v.Tokenize("ACCT", "1234567890")
	t2, _ := v.Tokenize("ACCT", "0987654321")
	if t1 == t2 {
		t.Fatal("expected different values to get different tokens")
	}
}

func TestTokenFormat(t *testing.T) {
	v := New()
	token, err := v.Tokenize("ACCT", "1234567890")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	if !strings.HasPrefix(token, "ACCT-") {
		t.Fatalf("expected token to start with ACCT-, got %q", token)
	}
	if !IsToken(token) {
		t.Fatalf("expected %q to match TokenPattern", token)
	}
}

func TestDetokenizeReturnsRealValue(t *testing.T) {
	v := New()
	token, err := v.Tokenize("SSN", "123-45-6789")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	real, err := v.Detokenize(token)
	if err != nil {
		t.Fatalf("detokenize: %v", err)
	}
	if real != "123-45-6789" {
		t.Fatalf("expected real value 123-45-6789, got %q", real)
	}
}

func TestDetokenizeUnknownTokenErrorReferencesTokenOnly(t *testing.T) {
	v := New()
	_, err := v.Detokenize("ACCT-does-not-exist")
	if err == nil {
		t.Fatal("expected an error for an unknown token")
	}
	if !strings.Contains(err.Error(), "ACCT-does-not-exist") {
		t.Fatalf("expected the error to reference the token, got: %v", err)
	}
}

func TestPurgeThenDetokenizeErrors(t *testing.T) {
	v := New()
	token, _ := v.Tokenize("ACCT", "1234567890")
	v.Purge()
	if _, err := v.Detokenize(token); err == nil {
		t.Fatal("expected detokenize to fail after purge")
	} else if strings.Contains(err.Error(), "1234567890") {
		t.Fatalf("purged-vault error must never contain the real value, got: %v", err)
	}
}

func TestPurgeThenTokenizeErrors(t *testing.T) {
	v := New()
	v.Purge()
	if _, err := v.Tokenize("ACCT", "1234567890"); err == nil {
		t.Fatal("expected tokenize to fail after purge")
	}
}

func TestPurgeIsSafeToCallMultipleTimes(t *testing.T) {
	v := New()
	_, _ = v.Tokenize("ACCT", "1234567890")
	v.Purge()
	v.Purge()
	v.Purge()
	if !v.Purged() {
		t.Fatal("expected vault to report purged")
	}
}

func TestPurgeZeroesUnderlyingBytesBeforeDeleting(t *testing.T) {
	v := New()
	token, _ := v.Tokenize("ACCT", "1234567890")
	v.mu.RLock()
	backing := v.tokens[token]
	v.mu.RUnlock()
	v.Purge()
	for i, b := range backing {
		if b != 0 {
			t.Fatalf("expected backing byte %d to be zeroed after purge, got %d", i, b)
		}
	}
}

func TestUsedTokensContainsOnlyTokenIDs(t *testing.T) {
	v := New()
	token, _ := v.Tokenize("SSN", "123-45-6789")
	if _, err := v.Detokenize(token); err != nil {
		t.Fatalf("detokenize: %v", err)
	}
	used := v.UsedTokens()
	if len(used) != 1 || used[0] != token {
		t.Fatalf("expected UsedTokens to contain exactly [%s], got %v", token, used)
	}
	for _, u := range used {
		if strings.Contains(u, "123-45-6789") {
			t.Fatal("UsedTokens must never contain a real value")
		}
	}
}

func TestUsedTokensDeduplicatesRepeatedDetokenize(t *testing.T) {
	v := New()
	token, _ := v.Tokenize("SSN", "123-45-6789")
	_, _ = v.Detokenize(token)
	_, _ = v.Detokenize(token)
	_, _ = v.Detokenize(token)
	if len(v.UsedTokens()) != 1 {
		t.Fatalf("expected repeated detokenize of the same token to appear once, got %v", v.UsedTokens())
	}
}

func TestConcurrentTokenizeAndDetokenize(t *testing.T) {
	v := New()
	const goroutines = 50
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(n int) {
			defer wg.Done()
			token, err := v.Tokenize("ACCT", "1234567890")
			if err != nil {
				t.Errorf("tokenize: %v", err)
				return
			}
			if _, err := v.Detokenize(token); err != nil {
				t.Errorf("detokenize: %v", err)
			}
			_ = v.Count()
			_ = v.UsedTokens()
		}(i)
	}
	wg.Wait()
	if v.Count() != 1 {
		t.Fatalf("expected all goroutines to share one token for the same value, got %d distinct entities", v.Count())
	}
}

func TestConcurrentPurgeIsRace_Free(t *testing.T) {
	v := New()
	for i := 0; i < 20; i++ {
		_, _ = v.Tokenize("ACCT", string(rune('a'+i)))
	}
	var wg sync.WaitGroup
	wg.Add(3)
	for i := 0; i < 3; i++ {
		go func() {
			defer wg.Done()
			v.Purge()
		}()
	}
	wg.Wait()
	if !v.Purged() {
		t.Fatal("expected vault to be purged")
	}
}
