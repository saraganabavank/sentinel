// Package tracelog prints labeled before/after payloads at a handful of
// pipeline chokepoints (PII masking, the Sentinel MCP gateway, an LLM
// provider call) so a developer can watch a real request flow through the
// system -- see hack/demo/trace.sh, which starts the demo with
// SENTINEL_TRACE=1 and greps the server log for one stage's block. It is a
// debug aid only: Emit is a no-op unless that env var is set, so it costs
// nothing on the normal request path.
package tracelog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

var (
	once    sync.Once
	enabled bool
)

// Enabled reports whether SENTINEL_TRACE=1 was set at process start.
func Enabled() bool {
	once.Do(func() { enabled = os.Getenv("SENTINEL_TRACE") == "1" })
	return enabled
}

// Emit writes one stage's before/after pair to stderr, bounded by grep/awk-
// able "[TRACE:<stage>:BEGIN ...]" / "[TRACE:<stage>:END]" markers. before
// and after may be []byte (rendered as pretty-printed JSON), a string
// (rendered as-is), or any other value (marshaled to indented JSON).
func Emit(stage, meta string, before, after any) {
	if !Enabled() {
		return
	}
	fmt.Fprintf(os.Stderr, "[TRACE:%s:BEGIN %s]\n", stage, meta)
	fmt.Fprintln(os.Stderr, "-- before --")
	fmt.Fprintln(os.Stderr, render(before))
	fmt.Fprintln(os.Stderr, "-- after --")
	fmt.Fprintln(os.Stderr, render(after))
	fmt.Fprintf(os.Stderr, "[TRACE:%s:END]\n", stage)
}

func render(v any) string {
	switch typed := v.(type) {
	case nil:
		return "(none)"
	case string:
		return typed
	case []byte:
		return prettyJSON(typed)
	default:
		raw, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return fmt.Sprintf("%v", typed)
		}
		return string(raw)
	}
}

func prettyJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}
