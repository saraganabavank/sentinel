// fake_llm is a throwaway stand-in for a real OpenAI-compatible chat
// completions endpoint, used only by `make demo-up` (see ../../../Makefile)
// so the full admission/classification/tokenization pipeline can be
// exercised locally without a real API key. It inspects the system prompt to
// guess which phase of the pipeline is calling it and returns a canned
// response; it has no other purpose and ships in hack/, not cmd/.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var tokenPattern = regexp.MustCompile(`[A-Z][A-Z0-9_]*-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func main() {
	http.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var system, user string
		for _, m := range req.Messages {
			if m.Role == "system" {
				system = m.Content
			}
			if m.Role == "user" {
				user = m.Content
			}
		}
		fmt.Println("=================================================================")
		fmt.Println("LLM RECEIVED system prompt:")
		fmt.Println(system)
		fmt.Println("LLM RECEIVED user prompt:")
		fmt.Println(user)
		fmt.Println("=================================================================")

		var content string
		switch {
		case strings.Contains(system, "Choose exactly one tool"):
			tokens := tokenPattern.FindAllString(user, -1)
			// FAILED (uppercase) + accountNumber match banking-mcp's real
			// search_transactions schema (hack/demo/fakemcp/internal/tools) --
			// it rejects unknown fields and lowercase enum values outright.
			args := map[string]any{"status": "FAILED"}
			for _, tok := range tokens {
				switch {
				case strings.HasPrefix(tok, "ACCT-"):
					args["accountNumber"] = tok
				case strings.HasPrefix(tok, "CUST_NAME-"):
					args["customer_name"] = tok
				}
			}
			payload, _ := json.Marshal(map[string]any{"tool": "search_transactions", "args": args})
			content = string(payload)
		case strings.Contains(system, "real data fetched"):
			content = fmt.Sprintf("Combined analysis based on the data and regulations for: %s", user)
		default:
			content = fmt.Sprintf("Knowledge answer for: %s", user)
		}
		resp := map[string]any{"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	addr := os.Args[1]
	log.Printf("fake LLM listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
