// Package util holds small, dependency-free helpers shared across
// repository and tool handlers -- pagination and generic slice utilities
// that don't belong to any one domain (users vs transactions).
package util

// DefaultLimit and MaxLimit bound list_transactions/search_transactions
// pagination: a request with no limit gets DefaultLimit rows; a request
// asking for more than MaxLimit is clamped rather than rejected, so a
// large or missing limit degrades gracefully instead of erroring or
// returning the entire dataset.
const (
	DefaultLimit = 20
	MaxLimit     = 200
)

// NormalizeLimit applies the DefaultLimit/MaxLimit contract described above.
func NormalizeLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}

// NormalizeOffset rejects a negative offset (treated as 0) rather than
// letting it panic a slice bounds check.
func NormalizeOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}

// Paginate slices items[offset:offset+limit], clamping both bounds to the
// slice's actual length -- offset past the end returns an empty (non-nil)
// slice rather than panicking, and total is the pre-pagination count so
// callers can report "N of M" without a second query.
func Paginate[T any](items []T, limit, offset int) (page []T, total int) {
	total = len(items)
	offset = NormalizeOffset(offset)
	limit = NormalizeLimit(limit)
	if offset >= total {
		return []T{}, total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return items[offset:end], total
}
