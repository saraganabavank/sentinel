// useSentinelAPI wraps the real Sentinel HTTP surface — GET /v1/providers,
// POST /v1/ask, GET /v1/whoami, GET /v1/audit — with consistent auth headers
// and error normalization. There is no /api/* namespace in this server;
// every route lives under /v1/.
window.Sentinel = window.Sentinel || {};

// /v1/ask wraps every LLM provider call failure as
// `request execution failed: provider "<name>" returned <code> <status text>: <raw upstream body>`
// (see internal/llm/http_provider.go's `provider %q returned %s: %s`) and
// always returns it as a 500, even though the upstream failure -- e.g.
// Gemini's 429 RESOURCE_EXHAUSTED quota errors -- is far more specific than
// "internal error". Pull the provider name/status and, where the upstream
// body is JSON (Gemini's `[{"error": {...}}]` shape, OpenAI's
// `{"error": {...}}` shape), its message/retry info back out so the error
// bubble in the UI says what actually happened instead of a generic string.
function parseProviderError(rawMessage) {
  if (!rawMessage) return null;
  const match = /provider "([^"]+)" returned (\d+)\s+([^:]*):\s*([\s\S]*)$/.exec(rawMessage);
  if (!match) return null;
  const [, provider, httpCode, statusText, payload] = match;

  let detail = null;
  try {
    let parsed = JSON.parse(payload.trim());
    if (Array.isArray(parsed)) parsed = parsed[0];
    const upstreamError = parsed && parsed.error;
    if (upstreamError && upstreamError.message) {
      const details = Array.isArray(upstreamError.details) ? upstreamError.details : [];
      const retryInfo = details.find((d) => typeof d["@type"] === "string" && d["@type"].endsWith("RetryInfo"));
      detail = {
        message: truncate(upstreamError.message),
        status: upstreamError.status,
        retryDelay: retryInfo && retryInfo.retryDelay,
      };
    }
  } catch (err) {
    // Upstream body wasn't JSON, or didn't match a known error shape --
    // fall back to the plain provider/status text below.
  }

  const isRateLimited = Number(httpCode) === 429 || (detail && detail.status === "RESOURCE_EXHAUSTED");
  if (isRateLimited) {
    const retry = detail && detail.retryDelay ? ` Retry in ${detail.retryDelay}.` : "";
    const reason = detail && detail.message ? ` ${detail.message}` : "";
    return `Provider "${provider}" is rate-limited or out of quota.${reason}${retry}`;
  }
  if (detail && detail.message) {
    return `Provider "${provider}" returned an error: ${detail.message}`;
  }
  return `Provider "${provider}" returned ${httpCode} ${statusText.trim()}.`;
}

function truncate(message, maxLen = 160) {
  const clean = String(message).replace(/\s+/g, " ").trim();
  return clean.length > maxLen ? `${clean.slice(0, maxLen - 1)}…` : clean;
}

function friendlyError(status, rawMessage) {
  if (status === 401) return "Your session has expired. Please sign in again.";
  if (status === 403) return rawMessage && rawMessage.includes("policy")
    ? "You don't have permission to perform this action."
    : "This request was blocked by Sentinel's policy engine.";
  if (status === 429) return "Too many requests — please slow down and try again.";
  if (status >= 500) {
    return parseProviderError(rawMessage) || "Sentinel hit an internal error. Please try again.";
  }
  return rawMessage || "Something went wrong.";
}

window.Sentinel.useSentinelAPI = function useSentinelAPI(token) {
  const authHeaders = React.useMemo(
    () => ({ Authorization: `Bearer ${token}` }),
    [token]
  );

  const listProviders = React.useCallback(async () => {
    const resp = await fetch("/v1/providers", { headers: authHeaders });
    const body = await resp.json().catch(() => null);
    if (!resp.ok) {
      throw new Error(friendlyError(resp.status, body && body.error));
    }
    // /v1/providers returns every LLMProvider resource regardless of
    // status — there's no server-side "ready only" filter, so the UI
    // filters here rather than adding a parallel endpoint.
    return (body || []).filter((p) => p.status && p.status.phase === "Ready");
  }, [authHeaders]);

  const ask = React.useCallback(
    async (prompt, provider, { signal } = {}) => {
      const resp = await fetch("/v1/ask", {
        method: "POST",
        headers: { ...authHeaders, "Content-Type": "application/json" },
        body: JSON.stringify({ prompt, provider }),
        signal,
      });
      const body = await resp.json().catch(() => null);
      if (!resp.ok) {
        throw new Error(friendlyError(resp.status, body && body.error));
      }
      return body; // {answer, tool, masked, auditId, latencyMs, metadata}
    },
    [authHeaders]
  );

  const listAudit = React.useCallback(
    async (tail = 20) => {
      const resp = await fetch(`/v1/audit?tail=${tail}`, { headers: authHeaders });
      const body = await resp.json().catch(() => null);
      if (!resp.ok) {
        throw new Error(friendlyError(resp.status, body && body.error));
      }
      return body;
    },
    [authHeaders]
  );

  // Memoized so the returned object keeps a stable identity across
  // re-renders (as long as token doesn't change) -- useProviders' refresh
  // callback depends on this object, and without this it got a new
  // reference every render, re-firing its effect and re-fetching
  // /v1/providers in an infinite loop (ERR_INSUFFICIENT_RESOURCES).
  return React.useMemo(() => ({ listProviders, ask, listAudit }), [listProviders, ask, listAudit]);
};
