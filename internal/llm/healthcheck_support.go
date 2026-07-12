package llm

import (
	"encoding/base64"
	"strings"
)

// AnthropicAPIVersion is the API version Anthropic's Messages API requires
// on every request (the anthropic-version header) — a fixed,
// well-established value, not something that varies per deployment the way
// an endpoint or model does. Exported so ProviderController's health check
// (internal/controllers/provider_controller.go) can send the same header a
// real Anthropic request needs; the langchaingo anthropic client (see
// factory.go) sets this same header internally for actual Generate calls.
const AnthropicAPIVersion = "2023-06-01"

// BuildAuthHeader is a standalone helper (not used by NewProvider/Generate —
// langchaingo's clients set their own auth headers internally) kept only so
// ProviderController's health check can probe an endpoint with the same
// auth header a request to that endpoint would need, without spending a
// real Generate call just to check reachability.
func BuildAuthHeader(authType, authHeaderName, credential string) (header, value string) {
	if credential == "" {
		return "", ""
	}
	if authHeaderName == "" {
		authHeaderName = "Authorization"
	}
	if strings.EqualFold(authType, "Basic") {
		return authHeaderName, "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
	}
	return authHeaderName, "Bearer " + credential
}
