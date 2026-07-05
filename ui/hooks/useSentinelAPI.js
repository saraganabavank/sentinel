// useSentinelAPI wraps the real Sentinel HTTP surface — GET /v1/providers,
// POST /v1/ask, GET /v1/whoami, GET /v1/audit — with consistent auth headers
// and error normalization. There is no /api/* namespace in this server;
// every route lives under /v1/.
window.Sentinel = window.Sentinel || {};

function friendlyError(status, rawMessage) {
  if (status === 401) return "Your session has expired. Please sign in again.";
  if (status === 403) return rawMessage && rawMessage.includes("policy")
    ? "You don't have permission to perform this action."
    : "This request was blocked by Sentinel's policy engine.";
  if (status === 429) return "Too many requests — please slow down and try again.";
  if (status >= 500) return "Sentinel hit an internal error. Please try again.";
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

  return { listProviders, ask, listAudit };
};
