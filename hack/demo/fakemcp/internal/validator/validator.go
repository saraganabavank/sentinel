// Package validator centralizes every input-validation rule tool handlers
// need (required fields, date formats, amount ranges, and the enum domains
// for transaction type/status/channel), so a handler never hand-rolls its
// own ad hoc checks and every rejected request gets the same descriptive
// error shape.
package validator

import (
	"fmt"
	"strings"
	"time"

	"github.com/saraganabavank/sentinel/hack/demo/fakemcp/internal/models"
)

// ValidationError reports every rule a request violated in one place,
// rather than failing fast on the first bad field -- a caller correcting
// three bad parameters gets three error messages back on the first retry,
// not three separate round trips.
type ValidationError struct {
	Issues []string
}

func (e *ValidationError) Error() string {
	return "validation failed: " + strings.Join(e.Issues, "; ")
}

// HasErrors reports whether any issue was recorded.
func (e *ValidationError) HasErrors() bool { return e != nil && len(e.Issues) > 0 }

// Add records one validation failure. Safe to call on a nil-issues
// ValidationError since it's only ever constructed via New below.
func (e *ValidationError) Add(format string, args ...any) {
	e.Issues = append(e.Issues, fmt.Sprintf(format, args...))
}

// New returns an empty ValidationError ready for Add calls; check
// HasErrors() (or ErrorOrNil) once every rule has run.
func New() *ValidationError { return &ValidationError{} }

// ErrorOrNil returns e as an error if it recorded any issues, or nil
// otherwise -- the usual "return validation result" tail of a handler.
func (e *ValidationError) ErrorOrNil() error {
	if e.HasErrors() {
		return e
	}
	return nil
}

// dateLayouts covers data/transactions.json's RFC3339 timestamps plus the
// looser date-only shape a caller (or an LLM) is more likely to type.
var dateLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"}

// ParseDate parses s against every supported layout, returning a
// descriptive error (not just "parse failed") when none match. An empty
// string is not itself an error -- callers decide whether a date is
// required.
func ParseDate(s string) (time.Time, error) {
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date %q: expected RFC3339 (e.g. 2026-01-02T15:04:05Z) or YYYY-MM-DD", s)
}

// Required adds an issue if value is empty/whitespace-only.
func Required(e *ValidationError, field, value string) {
	if strings.TrimSpace(value) == "" {
		e.Add("%s is required", field)
	}
}

// OptionalDate parses raw if non-empty, recording a descriptive issue on
// e for an unparseable value instead of returning a bare error -- lets a
// handler validate several optional date fields in one pass.
func OptionalDate(e *ValidationError, field, raw string) *time.Time {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	t, err := ParseDate(raw)
	if err != nil {
		e.Add("%s: %v", field, err)
		return nil
	}
	return &t
}

// DateRange adds an issue if both bounds are set and from is after to.
func DateRange(e *ValidationError, from, to *time.Time) {
	if from != nil && to != nil && from.After(*to) {
		e.Add("fromDate (%s) must not be after toDate (%s)", from.Format(time.RFC3339), to.Format(time.RFC3339))
	}
}

// AmountRange adds an issue if both bounds are set and minAmount exceeds
// maxAmount, or either bound is negative -- a banking amount range can be
// zero (e.g. minAmount=0 for "show all debits") but never negative.
func AmountRange(e *ValidationError, min, max *float64) {
	if min != nil && *min < 0 {
		e.Add("minAmount must not be negative, got %.2f", *min)
	}
	if max != nil && *max < 0 {
		e.Add("maxAmount must not be negative, got %.2f", *max)
	}
	if min != nil && max != nil && *min > *max {
		e.Add("minAmount (%.2f) must not exceed maxAmount (%.2f)", *min, *max)
	}
}

// oneOf adds an issue unless value is empty (validated elsewhere via
// Required if it's mandatory) or an exact, case-insensitive match for one
// of allowed.
func oneOf(e *ValidationError, field, value string, allowed []string) {
	if value == "" {
		return
	}
	for _, candidate := range allowed {
		if strings.EqualFold(value, candidate) {
			return
		}
	}
	e.Add("%s %q is invalid: must be one of %s", field, value, strings.Join(allowed, ", "))
}

// TransactionType validates an optional transactionType filter/field.
func TransactionType(e *ValidationError, value string) {
	oneOf(e, "transactionType", value, models.ValidTransactionTypes)
}

// Status validates an optional status filter/field.
func Status(e *ValidationError, value string) {
	oneOf(e, "status", value, models.ValidStatuses)
}

// Channel validates an optional channel filter/field.
func Channel(e *ValidationError, value string) {
	oneOf(e, "channel", value, models.ValidChannels)
}

// SortOrder validates list_transactions' sortOrder parameter -- "asc" or
// "desc" (case-insensitive), empty defaults to "desc" (newest first) at
// the call site rather than being flagged here.
func SortOrder(e *ValidationError, value string) {
	if value == "" {
		return
	}
	if !strings.EqualFold(value, "asc") && !strings.EqualFold(value, "desc") {
		e.Add("sortOrder %q is invalid: must be \"asc\" or \"desc\"", value)
	}
}
