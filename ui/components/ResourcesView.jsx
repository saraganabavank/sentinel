window.Sentinel = window.Sentinel || {};

// RESOURCE_KINDS is the client-side registry of every Kind the API server
// knows about — mirrors resourceAliases/newResourceEndpoints in
// cmd/sentinelctl/cmd/print.go and internal/apiserver/resources.go. There's
// no server-side "list of kinds" endpoint to discover this from, so adding
// a Kind server-side means adding an entry here too.
//
// Secrets are the one asymmetric entry: GET /v1/secrets returns a flat
// {name, authType, creationTimestamp} — internal/apiserver/server.go's
// RedactedSecret — not the usual {metadata, spec, status} envelope (there's
// no GET /v1/secrets/{name} at all; Secrets are write-only). nameOf exists
// so the table/edit code below doesn't need a special case for that shape.
window.Sentinel.RESOURCE_KINDS = [
  {
    plural: "providers",
    kind: "LLMProvider",
    label: "Providers",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Provider", value: (o) => o.spec.provider },
      { header: "Model", value: (o) => o.spec.model },
      { header: "Phase", value: (o) => o.status && o.status.phase, phase: true },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "LLMProvider",
      metadata: { name: "" },
      spec: { provider: "openai", model: "", endpoint: "", secretRef: "", authType: "Bearer", authHeader: "Authorization", method: "POST", timeoutSeconds: 60 },
    }),
  },
  {
    plural: "datasources",
    kind: "DataSource",
    label: "Data Sources",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Type", value: (o) => o.spec.type },
      { header: "Transport", value: (o) => o.spec.transport || "—" },
      { header: "Phase", value: (o) => o.status && o.status.phase, phase: true },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "DataSource",
      metadata: { name: "" },
      spec: { type: "mcp", transport: "http", endpoint: "", secretRef: "" },
    }),
  },
  {
    plural: "policies",
    kind: "Policy",
    label: "Policies",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Role", value: (o) => o.spec.role },
      {
        header: "Data Sources",
        value: (o) => ((o.spec.allowedDataSources || []).map((d) => d.name).join(", ") || "—"),
      },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "Policy",
      metadata: { name: "" },
      spec: { role: "", allowedDataSources: [{ name: "default", allowedTools: [], deniedTools: [] }] },
    }),
  },
  {
    plural: "serviceaccounts",
    kind: "ServiceAccount",
    label: "Service Accounts",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Description", value: (o) => o.spec.description || "—" },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "ServiceAccount",
      metadata: { name: "" },
      spec: { description: "" },
    }),
  },
  {
    plural: "policybindings",
    kind: "PolicyBinding",
    label: "Policy Bindings",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Service Account", value: (o) => o.spec.serviceAccount },
      { header: "Policy", value: (o) => o.spec.policy },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "PolicyBinding",
      metadata: { name: "" },
      spec: { serviceAccount: "", policy: "" },
    }),
  },
  {
    plural: "piipolicies",
    kind: "PIIPolicy",
    label: "PII Policies",
    nameOf: (o) => o.metadata.name,
    columns: [
      { header: "Name", value: (o) => o.metadata.name },
      { header: "Domain", value: (o) => o.spec.domain || "—" },
      { header: "Rules", value: (o) => (o.spec.rules || []).length },
      { header: "Phase", value: (o) => o.status && o.status.phase, phase: true },
    ],
    scaffold: () => ({
      apiVersion: "sentinel.io/v1",
      kind: "PIIPolicy",
      metadata: { name: "" },
      spec: { domain: "", rules: [{ name: "", type: "regex", pattern: "", action: "mask" }] },
    }),
  },
  {
    plural: "secrets",
    kind: "Secret",
    label: "Secrets",
    writeOnly: true,
    nameOf: (o) => o.name,
    columns: [
      { header: "Name", value: (o) => o.name },
      { header: "Auth Type", value: (o) => o.authType || "—" },
      { header: "Created", value: (o) => (o.creationTimestamp ? new Date(o.creationTimestamp).toLocaleString() : "—") },
    ],
    scaffold: (name, existing) => ({
      apiVersion: "sentinel.io/v1",
      kind: "Secret",
      metadata: { name: name || "" },
      spec: { authType: (existing && existing.authType) || "", data: { apiKey: "" } },
    }),
  },
];

const SECRET_WRITE_ONLY_HINT =
  "Secrets are write-only: Sentinel never returns stored values over the API, so this is a blank scaffold, not the live resource. Fill in the fields you need and save to apply.";

function KindTabs({ kinds, activePlural, onSelect }) {
  return (
    <div className="w-[180px] shrink-0 border-r border-[var(--border)] py-2 overflow-y-auto">
      {kinds.map((k) => (
        <button
          key={k.plural}
          onClick={() => onSelect(k.plural)}
          className={`w-full text-left px-3 py-2 text-sm rounded-lg mx-1.5 mb-0.5 ${
            k.plural === activePlural ? "bg-black/10 dark:bg-white/10 font-medium" : "hover:bg-black/5 dark:hover:bg-white/5"
          }`}
          style={{ width: "calc(100% - 12px)" }}
        >
          {k.label}
        </button>
      ))}
    </div>
  );
}

function ResourceTable({ kindMeta, items, onEdit, onDelete }) {
  if (items.length === 0) {
    return <p className="text-sm text-[var(--text-secondary)] py-6 text-center">No {kindMeta.label.toLowerCase()} yet.</p>;
  }
  return (
    <table className="w-full text-sm">
      <thead>
        <tr className="text-left text-[var(--text-secondary)] border-b border-[var(--border)]">
          {kindMeta.columns.map((c) => (
            <th key={c.header} className="pb-2 font-normal pr-4">{c.header}</th>
          ))}
          <th className="pb-2 font-normal w-[110px]">Actions</th>
        </tr>
      </thead>
      <tbody>
        {items.map((item) => {
          const name = kindMeta.nameOf(item);
          return (
            <tr key={name} className="border-b border-[var(--border)]/50">
              {kindMeta.columns.map((c) => (
                <td key={c.header} className="py-2 pr-4">
                  {c.phase ? (
                    <>
                      <window.Sentinel.StatusDot phase={c.value(item)} /> <span className="ml-1">{c.value(item) || "—"}</span>
                    </>
                  ) : (
                    String(c.value(item) ?? "—")
                  )}
                </td>
              ))}
              <td className="py-2">
                <button onClick={() => onEdit(item)} className="text-xs px-2 py-1 rounded hover:bg-black/10 dark:hover:bg-white/10 mr-1">
                  Edit
                </button>
                <button onClick={() => onDelete(item)} className="text-xs px-2 py-1 rounded hover:bg-black/10 dark:hover:bg-white/10 text-[var(--error)]">
                  Delete
                </button>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

window.Sentinel.ResourcesView = function ResourcesView({ api, onBack }) {
  const kinds = window.Sentinel.RESOURCE_KINDS;
  const [activePlural, setActivePlural] = React.useState(kinds[0].plural);
  const [items, setItems] = React.useState([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");
  const [editor, setEditor] = React.useState(null); // JSON editor: { title, initialObject, originalName, hint }
  // formEditor: the rich field-form editor (ResourceFormModal), used only
  // for providers/datasources -- see isFormKind below. { initialResource,
  // existingSecrets }; initialResource null means "create".
  const [formEditor, setFormEditor] = React.useState(null);

  const kindMeta = kinds.find((k) => k.plural === activePlural);
  // Providers and DataSources always pair with a Secret (SecretRef) --
  // ResourceFormModal handles creating/reusing that Secret in the same
  // window. Policies/ServiceAccounts/PolicyBindings have no secret-pairing
  // wrinkle but still get a real form (a DataSource+tool picker for
  // Policy's AllowedDataSources, dropdowns for PolicyBinding's references,
  // a trivial two-field form for ServiceAccount) instead of raw JSON --
  // see fetchFormRefs below for what reference data each Kind's form needs.
  // The remaining Kind (PIIPolicy) has no natural picker (regex rules
  // aren't drawn from another resource) and stays on the plain JSON editor.
  const isFormKind =
    activePlural === "providers" ||
    activePlural === "datasources" ||
    activePlural === "policies" ||
    activePlural === "serviceaccounts" ||
    activePlural === "policybindings";

  // fetchFormRefs loads whichever other Kinds' resources activePlural's
  // form needs to populate its dropdowns/pickers -- e.g. PolicyBinding's
  // form needs the live list of ServiceAccounts and Policies to choose
  // from, Policy's form needs DataSources (each carries its own discovered
  // tools in spec.tools). Errors are
  // reported the same way refresh() does, and don't block opening the
  // form (worst case a picker renders with no options to choose from).
  const fetchFormRefs = React.useCallback(
    async (plural) => {
      const safe = (p) => api.listResources(p).catch((err) => { setError(err.message); return []; });
      if (plural === "providers" || plural === "datasources") {
        return { secrets: await safe("secrets") };
      }
      if (plural === "policybindings") {
        const [serviceAccounts, policies] = await Promise.all([safe("serviceaccounts"), safe("policies")]);
        return { serviceAccounts, policies };
      }
      if (plural === "policies") {
        return { datasources: await safe("datasources") };
      }
      return {};
    },
    [api]
  );

  // Guards against two races that both crash ResourceTable: switching Kind
  // tabs re-renders immediately with the new kindMeta (new columns/nameOf)
  // while `items` still holds the *previous* Kind's array — Secrets in
  // particular have a completely different flat {name, authType, ...}
  // shape (no .metadata) with none of the other Kinds', so e.g. rendering
  // a Secret row through LLMProvider's `o.metadata.name` column accessor
  // throws and takes the whole tree down with no error boundary above it.
  // requestedPluralRef additionally drops an in-flight response that's no
  // longer for the active tab (switch away and back before the first
  // request resolves), so an out-of-order response can't do the same thing.
  const requestedPluralRef = React.useRef(activePlural);

  const handleSelectKind = (plural) => {
    if (plural === activePlural) return;
    setActivePlural(plural);
    setItems([]);
    setError("");
  };

  const refresh = React.useCallback(async () => {
    const requestedPlural = activePlural;
    requestedPluralRef.current = requestedPlural;
    setLoading(true);
    setError("");
    try {
      const list = await api.listResources(requestedPlural);
      if (requestedPluralRef.current !== requestedPlural) return;
      setItems(list || []);
    } catch (err) {
      if (requestedPluralRef.current !== requestedPlural) return;
      setError(err.message);
    } finally {
      if (requestedPluralRef.current === requestedPlural) setLoading(false);
    }
  }, [api, activePlural]);

  React.useEffect(() => {
    refresh();
  }, [refresh]);

  const handleNew = async () => {
    if (isFormKind) {
      const refs = await fetchFormRefs(activePlural);
      setFormEditor({ initialResource: null, refs });
      return;
    }
    setEditor({
      title: `New ${kindMeta.kind}`,
      initialObject: kindMeta.scaffold(),
      originalName: null,
      hint: kindMeta.writeOnly ? SECRET_WRITE_ONLY_HINT : null,
    });
  };

  const handleEdit = async (item) => {
    const name = kindMeta.nameOf(item);
    if (isFormKind) {
      try {
        const [full, refs] = await Promise.all([api.getResource(activePlural, name), fetchFormRefs(activePlural)]);
        setFormEditor({ initialResource: full, refs });
      } catch (err) {
        setError(err.message);
      }
      return;
    }
    if (kindMeta.writeOnly) {
      // No GET /v1/secrets/{name} exists (write-only) -- build the same
      // blank-scaffold-prefilled-with-authType `sentinelctl edit secret`
      // itself falls back to, from the redacted list row already in hand.
      setEditor({
        title: `Edit ${kindMeta.kind} "${name}"`,
        initialObject: kindMeta.scaffold(name, item),
        originalName: name,
        hint: SECRET_WRITE_ONLY_HINT,
      });
      return;
    }
    try {
      const full = await api.getResource(activePlural, name);
      setEditor({ title: `Edit ${kindMeta.kind} "${name}"`, initialObject: full, originalName: name, hint: null });
    } catch (err) {
      setError(err.message);
    }
  };

  const handleDelete = async (item) => {
    const name = kindMeta.nameOf(item);
    if (!window.confirm(`Delete ${kindMeta.kind} "${name}"? This cannot be undone.`)) return;
    try {
      await api.deleteResource(activePlural, name);
      await refresh();
    } catch (err) {
      setError(err.message);
    }
  };

  const handleSave = async (obj) => {
    await api.applyResource(obj);
    setEditor(null);
    await refresh();
  };

  // handleFormSave applies the Secret before the Provider/DataSource that
  // references it, so secretRef resolves the instant the resource's own
  // controller reconciles it -- the same order demo.sh's cmd_add_provider
  // and cmd_apply use for the bundled demo-llm-secret/demo-llm pair.
  const handleFormSave = async (resourceObj, secretObj) => {
    if (secretObj) await api.applyResource(secretObj);
    await api.applyResource(resourceObj);
    setFormEditor(null);
    await refresh();
  };

  // handleSwitchToJSON hands off from the field-form editor to the plain
  // JSON one, prefilled with whatever the form had built so far -- an
  // escape hatch for fields the form doesn't cover (e.g. a DataSource
  // secret's generic key/value data map instead of the typed MCP fields).
  const handleSwitchToJSON = (resourceObj) => {
    const originalName = formEditor && formEditor.initialResource ? kindMeta.nameOf(formEditor.initialResource) : null;
    setFormEditor(null);
    setEditor({
      title: originalName ? `Edit ${kindMeta.kind} "${originalName}"` : `New ${kindMeta.kind}`,
      initialObject: resourceObj,
      originalName,
      hint: null,
    });
  };

  return (
    <div className="h-full w-full flex flex-col bg-[var(--chat-bg)]">
      <div className="flex items-center gap-3 px-4 h-14 border-b border-[var(--border)] shrink-0">
        <button onClick={onBack} className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5" aria-label="Back to chat">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
            <path d="M19 12H5M12 19l-7-7 7-7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
        <span className="text-sm font-semibold">Resources</span>
        <div className="flex-1" />
        <button onClick={refresh} className="text-xs px-2.5 py-1.5 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5">
          {loading ? "Refreshing…" : "Refresh"}
        </button>
        <button onClick={handleNew} className="text-xs px-2.5 py-1.5 rounded-lg bg-blue-600 text-white">
          + New {kindMeta.kind}
        </button>
      </div>

      <div className="flex-1 flex overflow-hidden">
        <KindTabs kinds={kinds} activePlural={activePlural} onSelect={handleSelectKind} />
        <div className="flex-1 overflow-y-auto p-4">
          {error && <p className="text-sm text-[var(--error)] mb-3">{error}</p>}
          <ResourceTable kindMeta={kindMeta} items={items} onEdit={handleEdit} onDelete={handleDelete} />
        </div>
      </div>

      {editor && (
        <window.Sentinel.ResourceEditorModal
          title={editor.title}
          initialObject={editor.initialObject}
          originalName={editor.originalName}
          hint={editor.hint}
          onSave={handleSave}
          onClose={() => setEditor(null)}
        />
      )}

      {formEditor && (
        <window.Sentinel.ResourceFormModal
          plural={activePlural}
          kindLabel={kindMeta.kind}
          initialResource={formEditor.initialResource}
          existingSecrets={formEditor.refs.secrets || []}
          existingServiceAccounts={formEditor.refs.serviceAccounts || []}
          existingPolicies={formEditor.refs.policies || []}
          existingDataSources={formEditor.refs.datasources || []}
          onSave={handleFormSave}
          onClose={() => setFormEditor(null)}
          onSwitchToJSON={handleSwitchToJSON}
        />
      )}
    </div>
  );
};
