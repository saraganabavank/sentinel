// useResources is the CRUD counterpart to useSentinelAPI: that hook covers
// the chat-facing surface (ask/providers/audit), this one covers the
// resource-admin surface every Kind shares — GET /v1/{plural}[/{name}],
// POST /v1/apply, DELETE /v1/{plural}/{name} — the same routes
// sentinelctl's get/edit/apply/delete commands use. window.Sentinel.RESOURCE_KINDS
// (see ResourcesView.jsx) is the client-side registry of which Kinds exist;
// this hook doesn't hardcode any of them, so it works for all six unchanged.
window.Sentinel = window.Sentinel || {};

function resourceFriendlyError(status, body) {
  const message = body && (body.error || body.message);
  if (status === 401) return "Your session has expired. Please sign in again.";
  if (status === 403) return "You don't have permission to perform this action.";
  if (status === 404) return "Not found — it may have already been deleted.";
  return message || `Request failed (${status}).`;
}

window.Sentinel.useResources = function useResources(token) {
  const authHeaders = React.useMemo(() => ({ Authorization: `Bearer ${token}` }), [token]);

  const listResources = React.useCallback(
    async (plural) => {
      const resp = await fetch(`/v1/${plural}`, { headers: authHeaders });
      const body = await resp.json().catch(() => null);
      if (!resp.ok) throw new Error(resourceFriendlyError(resp.status, body));
      return body || [];
    },
    [authHeaders]
  );

  // getResource has no fallback for Secrets: there is deliberately no
  // GET /v1/secrets/{name} route anywhere in the server (Secrets are
  // write-only, see internal/apiserver/resources.go's newSecretApplyEndpoint)
  // — ResourcesView handles that Kind by building a blank scaffold from the
  // redacted list row instead of calling this.
  const getResource = React.useCallback(
    async (plural, name) => {
      const resp = await fetch(`/v1/${plural}/${encodeURIComponent(name)}`, { headers: authHeaders });
      const body = await resp.json().catch(() => null);
      if (!resp.ok) throw new Error(resourceFriendlyError(resp.status, body));
      return body;
    },
    [authHeaders]
  );

  // applyResource is a single create-or-update endpoint for every Kind (see
  // POST /v1/apply's Kind-dispatch in internal/apiserver/server.go's
  // handleApply) — which one it creates/updates is read from the payload's
  // own "kind" field, not a URL segment.
  const applyResource = React.useCallback(
    async (obj) => {
      const resp = await fetch("/v1/apply", {
        method: "POST",
        headers: { ...authHeaders, "Content-Type": "application/json" },
        body: JSON.stringify(obj),
      });
      const body = await resp.json().catch(() => null);
      if (!resp.ok) throw new Error(resourceFriendlyError(resp.status, body));
      return body;
    },
    [authHeaders]
  );

  const deleteResource = React.useCallback(
    async (plural, name) => {
      const resp = await fetch(`/v1/${plural}/${encodeURIComponent(name)}`, {
        method: "DELETE",
        headers: authHeaders,
      });
      if (!resp.ok) {
        const body = await resp.json().catch(() => null);
        throw new Error(resourceFriendlyError(resp.status, body));
      }
    },
    [authHeaders]
  );

  return React.useMemo(
    () => ({ listResources, getResource, applyResource, deleteResource }),
    [listResources, getResource, applyResource, deleteResource]
  );
};
