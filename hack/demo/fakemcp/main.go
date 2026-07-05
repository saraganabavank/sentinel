// fake_mcp is a throwaway stand-in for a real MCP datasource, used only by
// `make demo-up` (see ../../../Makefile). It speaks the same JSON-RPC
// (tools/list, tools/call) internal/mcp's client speaks and returns one
// hardcoded transaction record containing fake PII, so tokenization/masking
// can be watched end-to-end without a real datasource behind it.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
)

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      string          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	Sentinel  map[string]any `json:"_sentinel"`
}

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "tools/list":
			result := map[string]any{
				"tools": []map[string]any{
					{
						"name":        "search_transactions",
						"description": "Search transactions",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"status":     map[string]any{"type": "string"},
								"account_id": map[string]any{"type": "string"},
							},
						},
					},
				},
			}
			raw, _ := json.Marshal(result)
			writeResult(w, req.ID, raw)
		case "tools/call":
			var params toolCallParams
			_ = json.Unmarshal(req.Params, &params)
			fmt.Println("=================================================================")
			fmt.Printf("MCP SERVER RECEIVED tool call %q with arguments: %#v\n", params.Name, params.Arguments)
			fmt.Printf("MCP SERVER RECEIVED _sentinel metadata: %#v\n", params.Sentinel)
			fmt.Println("=================================================================")
			text := `[{"id":"txn_001","status":"failed","amount":450.00,"account_number":"1234567890","ssn":"123-45-6789","customer_name":"John Smith","timestamp":"2026-07-01T10:00:00Z"}]`
			result := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
			raw, _ := json.Marshal(result)
			writeResult(w, req.ID, raw)
		default:
			writeResult(w, req.ID, json.RawMessage(`{}`))
		}
	})
	addr := os.Args[1]
	log.Printf("fake MCP server listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func writeResult(w http.ResponseWriter, id string, result json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}
