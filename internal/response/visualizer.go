// Package response builds chart/table-ready enrichment on top of an
// already-masked tool result, for the UI to render as something richer than
// plain text. It never receives unmasked data: callers must mask first (see
// internal/dataplane/service.go's DefaultResponseBuilder, the only caller)
// -- Enrich has no access to a Vault or a datasource, so it has no way to
// even attempt an unmasked read, by construction.
package response

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Render hint values the UI switches on to pick a renderer.
const (
	RenderText        = "text"
	RenderTable       = "table"
	RenderChart       = "chart"
	RenderMetricCards = "metric_cards"
	RenderMixed       = "mixed"
)

// RichResponse carries the enrichment alongside (never instead of) the
// existing plain-text answer.
type RichResponse struct {
	Answer         string          `json:"answer"`
	RenderHint     string          `json:"render_hint"`
	StructuredData *StructuredData `json:"structured_data,omitempty"`
}

// StructuredData is intentionally loose -- Data/Sections are handed to the
// UI as-is; interpreting Type is ResponseRenderer's job, not Go's.
type StructuredData struct {
	Type     string          `json:"type"`
	Title    string          `json:"title,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Sections []Section       `json:"sections,omitempty"`
}

// Section is one piece of a "mixed" StructuredData, in display order.
type Section struct {
	Type    string           `json:"type"`
	Title   string           `json:"title,omitempty"`
	Content string           `json:"content,omitempty"`
	Data    json.RawMessage  `json:"data,omitempty"`
	Columns []string         `json:"columns,omitempty"`
	Rows    []map[string]any `json:"rows,omitempty"`
}

type metricCard struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Sub   string `json:"sub,omitempty"`
	Color string `json:"color,omitempty"`
	Trend string `json:"trend,omitempty"`
}

type pieSlice struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
	Color string `json:"color,omitempty"`
}

type Visualizer struct{}

func NewVisualizer() *Visualizer { return &Visualizer{} }

// Enrich never errors: any shape it doesn't recognize just falls back to a
// plain-text RichResponse, since the caller already has a good (masked)
// Answer either way -- enrichment is additive, not load-bearing.
//
// toolResult must already be masked -- see the package doc.
func (v *Visualizer) Enrich(toolName string, toolResult []byte, textAnswer string) *RichResponse {
	rich := &RichResponse{Answer: textAnswer, RenderHint: RenderText}
	if toolName == "" || len(toolResult) == 0 {
		return rich
	}

	var sd *StructuredData
	switch strings.ToLower(toolName) {
	case "search_transactions", "searchtransactions":
		sd = visualizeTransactions(toolResult)
	case "classify_transactions":
		sd = visualizeClassification(toolResult)
	case "get_account_balance":
		sd = visualizeAccountBalance(toolResult)
	case "get_customer_profile":
		sd = visualizeCustomerProfile(toolResult)
	}
	if sd != nil {
		rich.RenderHint = sd.Type
		rich.StructuredData = sd
	}
	return rich
}

// --- search_transactions ---

// txnView normalizes the two shapes search_transactions can come back in:
// the native SearchTransactionsTool's tools.QueryResult{Transactions:[...]}
// (internal/tools/registry.go) and the MCP fake_mcp's bare array
// (hack/demo/fakemcp/main.go) -- which one a request actually got depends
// on which datasource served it, so both are read here via key aliases
// instead of one fixed struct.
type txnView struct {
	ID         string
	Status     string
	Amount     float64
	Merchant   string
	Channel    string
	Timestamp  string
	FraudScore *float64
}

func extractTransactions(raw []byte) []txnView {
	var wrapped struct {
		Transactions []map[string]any `json:"transactions"`
	}
	var records []map[string]any
	if err := json.Unmarshal(raw, &wrapped); err == nil && len(wrapped.Transactions) > 0 {
		records = wrapped.Transactions
	} else {
		_ = json.Unmarshal(raw, &records)
	}
	if len(records) == 0 {
		return nil
	}
	views := make([]txnView, 0, len(records))
	for _, r := range records {
		views = append(views, txnView{
			ID:         firstString(r, "id", "transactionId", "transaction_id"),
			Status:     strings.ToUpper(firstString(r, "status")),
			Amount:     firstNumber(r, "amount"),
			Merchant:   firstString(r, "merchant", "customer_name"),
			Channel:    firstString(r, "channel"),
			Timestamp:  firstString(r, "timestamp", "occurred_at"),
			FraudScore: firstNumberPtr(r, "fraud_score", "fraudScore"),
		})
	}
	return views
}

// visualizeTransactions builds search_transactions' "mixed" view: metric
// cards, a table, and a status pie chart. Suspicious Count / Fraud Score
// only appear if the tool result actually carries a fraud_score field --
// Sentinel has no fraud model wired in today (see internal/tools and
// hack/demo/fakemcp), and fabricating a risk signal from nothing would be
// actively misleading in a compliance product, so this omits that
// card/column rather than inventing a number.
func visualizeTransactions(raw []byte) *StructuredData {
	txns := extractTransactions(raw)
	if len(txns) == 0 {
		return nil
	}

	failed := 0
	hasFraudScore := false
	suspicious := 0
	statusCounts := map[string]int{}
	for _, t := range txns {
		if t.Status == "FAILED" {
			failed++
		}
		statusCounts[displayStatus(t.Status)]++
		if t.FraudScore != nil {
			hasFraudScore = true
			if *t.FraudScore >= 0.7 {
				suspicious++
			}
		}
	}

	cards := []metricCard{
		{Label: "Total Found", Value: fmt.Sprintf("%d", len(txns)), Color: "blue"},
		{Label: "Failed Count", Value: fmt.Sprintf("%d", failed), Color: colorForCount(failed)},
	}
	if hasFraudScore {
		cards = append(cards, metricCard{Label: "Suspicious Count", Value: fmt.Sprintf("%d", suspicious), Color: colorForCount(suspicious)})
	}

	columns := []string{"ID", "Time", "Merchant", "Amount", "Status", "Channel"}
	if hasFraudScore {
		columns = append(columns, "Fraud Score")
	}
	rows := make([]map[string]any, 0, len(txns))
	for _, t := range txns {
		row := map[string]any{
			"ID":       t.ID,
			"Time":     t.Timestamp,
			"Merchant": t.Merchant,
			"Amount":   t.Amount,
			"Status":   displayStatus(t.Status),
			"Channel":  t.Channel,
		}
		if hasFraudScore {
			if t.FraudScore != nil {
				row["Fraud Score"] = *t.FraudScore
			} else {
				row["Fraud Score"] = nil
			}
		}
		rows = append(rows, row)
	}

	return &StructuredData{
		Type: RenderMixed,
		Sections: []Section{
			{Type: RenderMetricCards, Data: mustJSON(map[string]any{"cards": cards})},
			{Type: "table", Title: "Transactions", Columns: columns, Rows: rows},
			{Type: "pie_chart", Data: mustJSON(pieChartData("Transaction Status", statusCounts))},
		},
	}
}

// --- classify_transactions ---
//
// classify_transactions isn't a tool Sentinel actually has today (see
// internal/tools and hack/demo/fakemcp) -- this is forward-compatible best
// effort: it recognizes a result shape if one ever shows up (keyed on
// risk_level being present) and otherwise returns nil, same as any other
// tool this Visualizer doesn't recognize.
func visualizeClassification(raw []byte) *StructuredData {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	riskLevel := firstString(m, "risk_level", "riskLevel")
	if riskLevel == "" {
		return nil
	}
	total := int(firstNumber(m, "total", "total_transactions", "totalTransactions"))
	suspicious := int(firstNumber(m, "suspicious", "suspicious_count", "suspiciousCount"))
	failed := int(firstNumber(m, "failed", "failed_count", "failedCount"))
	success := int(firstNumber(m, "success", "success_count", "successCount"))
	pending := int(firstNumber(m, "pending", "pending_count", "pendingCount"))

	cards := []metricCard{
		{Label: "Risk Level", Value: riskLevel, Color: riskColor(riskLevel)},
		{Label: "Total Transactions", Value: fmt.Sprintf("%d", total), Color: "blue"},
		{Label: "Suspicious Count", Value: fmt.Sprintf("%d", suspicious), Color: colorForCount(suspicious)},
		{Label: "Failed Count", Value: fmt.Sprintf("%d", failed), Color: colorForCount(failed)},
	}
	counts := map[string]int{}
	if success > 0 {
		counts["Success"] = success
	}
	if failed > 0 {
		counts["Failed"] = failed
	}
	if suspicious > 0 {
		counts["Suspicious"] = suspicious
	}
	if pending > 0 {
		counts["Pending"] = pending
	}

	return &StructuredData{
		Type: RenderMixed,
		Sections: []Section{
			{Type: RenderMetricCards, Data: mustJSON(map[string]any{"cards": cards})},
			{Type: "pie_chart", Data: mustJSON(pieChartData("Transaction Classification", counts))},
		},
	}
}

// --- get_account_balance ---
//
// Also not a tool Sentinel has today -- same forward-compatible contract as
// classify_transactions above.
type accountView struct {
	AccountNumber string
	Balance       float64
	Type          string
	Branch        string
}

func extractAccounts(raw []byte) []accountView {
	var records []map[string]any
	var wrapped struct {
		Accounts []map[string]any `json:"accounts"`
	}
	switch {
	case json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Accounts) > 0:
		records = wrapped.Accounts
	default:
		var arr []map[string]any
		if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
			records = arr
		} else {
			var single map[string]any
			if err := json.Unmarshal(raw, &single); err == nil {
				if _, ok := single["balance"]; ok {
					records = []map[string]any{single}
				}
			}
		}
	}
	views := make([]accountView, 0, len(records))
	for _, r := range records {
		if _, ok := r["balance"]; !ok {
			continue
		}
		views = append(views, accountView{
			AccountNumber: firstString(r, "account_number", "accountNumber"),
			Balance:       firstNumber(r, "balance"),
			Type:          firstString(r, "type", "account_type"),
			Branch:        firstString(r, "branch"),
		})
	}
	return views
}

func visualizeAccountBalance(raw []byte) *StructuredData {
	accounts := extractAccounts(raw)
	if len(accounts) == 0 {
		return nil
	}
	cards := make([]metricCard, 0, len(accounts))
	for _, a := range accounts {
		label := "Account Balance"
		if a.AccountNumber != "" {
			label = fmt.Sprintf("Account %s", a.AccountNumber)
		}
		var sub []string
		if a.Type != "" {
			sub = append(sub, a.Type)
		}
		if a.Branch != "" {
			sub = append(sub, a.Branch)
		}
		cards = append(cards, metricCard{
			Label: label,
			Value: formatINR(a.Balance),
			Sub:   strings.Join(sub, " · "),
			Color: "green",
		})
	}
	return &StructuredData{Type: RenderMetricCards, Data: mustJSON(map[string]any{"cards": cards})}
}

// --- get_customer_profile ---
//
// Also not a tool Sentinel has today -- same forward-compatible contract.
func visualizeCustomerProfile(raw []byte) *StructuredData {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	kyc := firstString(m, "kyc_status", "kycStatus")
	if kyc == "" {
		return nil
	}
	risk := firstString(m, "risk_profile", "riskProfile")
	since := firstString(m, "customer_since", "customerSince")

	cards := []metricCard{
		{Label: "KYC Status", Value: kyc, Color: kycColor(kyc)},
	}
	if risk != "" {
		cards = append(cards, metricCard{Label: "Risk Profile", Value: risk, Color: riskColor(risk)})
	}
	if since != "" {
		cards = append(cards, metricCard{Label: "Customer Since", Value: since, Color: "blue"})
	}

	sections := []Section{{Type: RenderMetricCards, Data: mustJSON(map[string]any{"cards": cards})}}

	var accountsRaw []map[string]any
	if raw, ok := m["accounts"].([]any); ok {
		for _, item := range raw {
			if account, ok := item.(map[string]any); ok {
				accountsRaw = append(accountsRaw, account)
			}
		}
	}
	if len(accountsRaw) > 0 {
		rows := make([]map[string]any, 0, len(accountsRaw))
		for _, a := range accountsRaw {
			rows = append(rows, map[string]any{
				"Number":  firstString(a, "account_number", "accountNumber", "number"),
				"Type":    firstString(a, "type", "account_type"),
				"Balance": firstNumber(a, "balance"),
				"Branch":  firstString(a, "branch"),
			})
		}
		sections = append(sections, Section{Type: "table", Title: "Accounts", Columns: []string{"Number", "Type", "Balance", "Branch"}, Rows: rows})
	}

	return &StructuredData{Type: RenderMixed, Sections: sections}
}

// --- shared helpers ---

var statusColors = map[string]string{
	"SUCCESS":    "#22c55e",
	"FAILED":     "#ef4444",
	"SUSPICIOUS": "#f97316",
	"PENDING":    "#eab308",
}

var statusDisplayNames = map[string]string{
	"SUCCESS":    "Success",
	"FAILED":     "Failed",
	"SUSPICIOUS": "Suspicious",
	"PENDING":    "Pending",
}

func displayStatus(status string) string {
	if status == "" {
		return "Unknown"
	}
	if name, ok := statusDisplayNames[status]; ok {
		return name
	}
	return status
}

func pieChartData(title string, counts map[string]int) map[string]any {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	slices := make([]pieSlice, 0, len(names))
	for _, name := range names {
		slices = append(slices, pieSlice{Name: name, Value: counts[name], Color: statusColors[strings.ToUpper(name)]})
	}
	return map[string]any{"title": title, "data": slices}
}

func colorForCount(n int) string {
	if n > 0 {
		return "red"
	}
	return "green"
}

func riskColor(level string) string {
	switch strings.ToUpper(level) {
	case "HIGH":
		return "red"
	case "MEDIUM":
		return "yellow"
	case "LOW":
		return "green"
	default:
		return "grey"
	}
}

func kycColor(status string) string {
	switch strings.ToUpper(status) {
	case "VERIFIED":
		return "green"
	case "PENDING":
		return "yellow"
	default:
		return "grey"
	}
}

// formatINR renders 256000.5 as "₹2,56,000.50" (Indian digit grouping: the
// last 3 digits, then groups of 2).
func formatINR(amount float64) string {
	sign := ""
	if amount < 0 {
		sign = "-"
		amount = -amount
	}
	whole := int64(amount)
	frac := int64((amount-float64(whole))*100 + 0.5)
	wholeStr := fmt.Sprintf("%d", whole)

	var grouped string
	if len(wholeStr) <= 3 {
		grouped = wholeStr
	} else {
		last3 := wholeStr[len(wholeStr)-3:]
		rest := wholeStr[:len(wholeStr)-3]
		var parts []string
		for len(rest) > 2 {
			parts = append([]string{rest[len(rest)-2:]}, parts...)
			rest = rest[:len(rest)-2]
		}
		if rest != "" {
			parts = append([]string{rest}, parts...)
		}
		parts = append(parts, last3)
		grouped = strings.Join(parts, ",")
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, grouped, frac)
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func firstNumber(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k].(float64); ok {
			return v
		}
	}
	return 0
}

func firstNumberPtr(m map[string]any, keys ...string) *float64 {
	for _, k := range keys {
		if v, ok := m[k].(float64); ok {
			return &v
		}
	}
	return nil
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return raw
}
