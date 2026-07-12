window.Sentinel = window.Sentinel || {};

const Field = window.Sentinel.FormField;
const inputCls = window.Sentinel.formInputCls;

function Select({ value, onChange, options }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} className={inputCls}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>{o.label || o.value}</option>
      ))}
    </select>
  );
}

let comboboxIdCounter = 0;

// Combobox is a free-text input paired with a <datalist> of suggestions --
// unlike Select, any value can be typed in directly, not just one from the
// list. Used for Provider, where the built-in provider names cover the
// common case but ProviderController.resolveProvider (see
// internal/controllers/provider_controller.go) doesn't reject unrecognized
// ones -- generic-HTTP providers work by endpoint/method/authHeader alone,
// so locking the field to a fixed <select> would block using a provider
// name that isn't in this hardcoded list.
function Combobox({ value, onChange, options }) {
  const listId = React.useMemo(() => `combobox-${++comboboxIdCounter}`, []);
  return (
    <>
      <input
        list={listId}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className={inputCls}
      />
      <datalist id={listId}>
        {options.map((o) => (
          <option key={o.value} value={o.value}>{o.label && o.label !== o.value ? o.label : undefined}</option>
        ))}
      </datalist>
    </>
  );
}

// Mirrors internal/llm/provider_kind.go's Provider constants exactly --
// Combobox still lets any other value be typed in too (see its own doc
// comment), this list is just what's offered as a suggestion.
const PROVIDER_OPTIONS = ["openai", "anthropic", "googleai", "gemini", "ollama", "cohere", "mistral", "huggingface", "bedrock", "azureopenai", "deepseek"].map((v) => ({ value: v }));
const METHOD_OPTIONS = ["POST", "GET", "PUT", "DELETE"].map((v) => ({ value: v }));
const AUTH_TYPE_OPTIONS = [{ value: "Bearer" }, { value: "Basic" }];
const DATASOURCE_TYPE_OPTIONS = [{ value: "mcp", label: "mcp (Model Context Protocol server)" }, { value: "other", label: "other (direct host reachability check)" }];
const TRANSPORT_OPTIONS = [{ value: "http" }, { value: "stdio" }, { value: "sse" }];

// secretFieldsForProvider returns exactly the Secret.spec.data keys
// ProviderController.resolveCredential reads for the given provider/authType
// combination (internal/controllers/provider_controller.go) -- Bedrock's
// three AWS keys, username/password for Basic auth, or a single apiKey for
// everything else. Drives ProviderForm's "fixed" credential editor so the
// fields shown always match what the selected provider actually needs,
// instead of a freeform key/value list someone could mistype.
function secretFieldsForProvider(provider, authType) {
  if (provider === "bedrock") {
    return [
      { key: "awsAccessKeyId", label: "AWS Access Key ID" },
      { key: "awsSecretAccessKey", label: "AWS Secret Access Key" },
      { key: "awsSessionToken", label: "AWS Session Token (optional)" },
    ];
  }
  if ((authType || "").toLowerCase() === "basic") {
    return [
      { key: "username", label: "Username", mask: false },
      { key: "password", label: "Password" },
    ];
  }
  return [{ key: "apiKey", label: "API Key" }];
}

function defaultSecretRowsFor(provider, authType) {
  return secretFieldsForProvider(provider, authType).map((f) => ({ key: f.key, value: "" }));
}

// secretFieldKeysChanged reports whether provider/authType's required field
// set actually changed shape (not just re-ordered) -- used to gate reseeding
// so switching Method or Endpoint, which don't affect the field set, never
// touches genericRows.
function secretFieldKeysChanged(prevProvider, prevAuthType, nextProvider, nextAuthType) {
  const prevKeys = secretFieldsForProvider(prevProvider, prevAuthType).map((f) => f.key).join(",");
  const nextKeys = secretFieldsForProvider(nextProvider, nextAuthType).map((f) => f.key).join(",");
  return prevKeys !== nextKeys;
}

// nameChangePatch keeps newSecretName following Name as it's typed, unless
// the user has directly edited the Secret name field (secretNameTouched) --
// see initialStateFor's comment on secretNameTouched for why this matters.
// It also auto-detects an already-existing secret named "<name>-secret" and
// switches to "Use existing secret" with it pre-selected, unless the user
// has already made an explicit choice of their own (secretModeTouched) --
// this is the "prefill the secret fields if the secret already exists"
// behavior: since Secrets are write-only (see SecretFieldsEditor.jsx's doc
// comment), there are no *values* to prefill, but there's no reason to
// steer someone into "Create new secret" and a name collision on Save when
// the exact secret they'd want to reuse already exists under that name.
function nameChangePatch(state, name, existingSecrets) {
  const patch = { name };
  patch.newSecretName = state.secretNameTouched ? state.newSecretName : (name ? `${name}-secret` : "");
  if (!state.secretModeTouched) {
    const candidate = name ? `${name}-secret` : "";
    const match = candidate && existingSecrets.some((s) => s.name === candidate);
    patch.secretMode = match ? "existing" : "new";
    patch.existingSecretName = match ? candidate : "";
  }
  return patch;
}

function secretDataFromRows(rows) {
  const data = {};
  for (const row of rows) {
    if (row.key.trim()) data[row.key.trim()] = row.value;
  }
  return data;
}

// SecretModeSelector is the "none / use existing / create new" radio group
// shared by both Kinds below -- what varies per-Kind is only which fields
// appear under "create new" (SecretFieldsEditor's generic vs typed mode).
//
// "Use existing secret" additionally offers a collapsed-by-default "update
// this secret's values" section, using the same SecretFieldsEditor as
// "create new" -- rotating a credential shouldn't require leaving this
// window to go find the Secret on the Secrets tab. It's collapsed by
// default and starts blank (not just because values can't be read back --
// see SecretFieldsEditor's own doc comment -- but so simply referencing an
// existing secret, the common case, never risks submitting an update by
// accident). buildSecretObject only turns this into an actual Secret apply
// if the user typed something real into it.
function SecretModeSelector({
  mode, onChange, existingSecrets, existingName, onExistingChange, allowNone,
  secretKind, rows, onRowsChange, fields, typed, onTypedChange, updateExpanded, onToggleUpdateExpanded,
}) {
  return (
    <div className="space-y-3">
      <div className="flex gap-2">
        {allowNone && (
          <button type="button" onClick={() => onChange("none")} className={`text-xs px-2.5 py-1.5 rounded-lg border ${mode === "none" ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"}`}>
            No secret
          </button>
        )}
        <button type="button" onClick={() => onChange("existing")} className={`text-xs px-2.5 py-1.5 rounded-lg border ${mode === "existing" ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"}`}>
          Use existing secret
        </button>
        <button type="button" onClick={() => onChange("new")} className={`text-xs px-2.5 py-1.5 rounded-lg border ${mode === "new" ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"}`}>
          Create new secret
        </button>
      </div>
      {mode === "existing" && (
        <>
          <Field label="Secret">
            <Select
              value={existingName}
              onChange={onExistingChange}
              options={[{ value: "", label: "— select a secret —" }, ...existingSecrets.map((s) => ({ value: s.name }))]}
            />
          </Field>
          {existingName && (
            <div>
              <button type="button" onClick={onToggleUpdateExpanded} className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] flex items-center gap-1">
                <svg width="10" height="10" viewBox="0 0 24 24" fill="none" style={{ transform: updateExpanded ? "rotate(90deg)" : "none" }}>
                  <path d="M9 6l6 6-6 6" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
                Rotate/update "{existingName}"'s values
              </button>
              {updateExpanded && (
                <div className="mt-2 space-y-2">
                  <p className="text-xs text-[var(--error)]">
                    Secrets are write-only — Sentinel can't show what's already stored, so anything filled in below <strong>replaces this secret's entire value</strong> (not a merge). Leave everything blank to keep it exactly as it is.
                  </p>
                  {secretKind === "fixed" ? (
                    <window.Sentinel.SecretFieldsEditor mode="fixed" rows={rows} onRowsChange={onRowsChange} fields={fields} />
                  ) : secretKind === "generic" ? (
                    <window.Sentinel.SecretFieldsEditor mode="generic" rows={rows} onRowsChange={onRowsChange} />
                  ) : (
                    <window.Sentinel.SecretFieldsEditor mode="typed" typed={typed} onTypedChange={onTypedChange} />
                  )}
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  );
}

function ProviderForm({ state, setState, existingSecrets }) {
  const set = (patch) => setState((s) => ({ ...s, ...patch }));
  const isBedrock = state.provider === "bedrock";
  const isBasic = !isBedrock && (state.authType || "").toLowerCase() === "basic";
  const secretFields = secretFieldsForProvider(state.provider, state.authType);

  // reseedIfFieldSetChanged re-derives genericRows' key set whenever a
  // change to provider/authType would change which credential fields
  // apply (e.g. switching to Bedrock, or toggling Auth Type to Basic) --
  // but only while every row is still empty, so switching either dropdown
  // mid-edit never silently discards something already typed in.
  const reseedIfFieldSetChanged = (nextProvider, nextAuthType) => {
    const rowsUntouched = state.genericRows.every((r) => !r.value);
    const changed = secretFieldKeysChanged(state.provider, state.authType, nextProvider, nextAuthType);
    return changed && rowsUntouched ? defaultSecretRowsFor(nextProvider, nextAuthType) : state.genericRows;
  };

  return (
    <div className="space-y-4">
      <Field label="Name">
        <input value={state.name} onChange={(e) => set(nameChangePatch(state, e.target.value, existingSecrets))} disabled={state.editing} placeholder="my-provider" className={`${inputCls} disabled:opacity-60`} />
      </Field>
      <Field label="Provider">
        <Combobox
          value={state.provider}
          onChange={(v) => set({ provider: v, genericRows: reseedIfFieldSetChanged(v, state.authType) })}
          options={PROVIDER_OPTIONS}
        />
      </Field>
      <Field label="Model">
        <input value={state.model} onChange={(e) => set({ model: e.target.value })} placeholder="gpt-4o" className={inputCls} />
      </Field>
      <Field label="Endpoint">
        <input value={state.endpoint} onChange={(e) => set({ endpoint: e.target.value })} placeholder="https://api.openai.com/v1/chat/completions" className={`${inputCls} font-mono`} />
      </Field>
      {isBedrock ? (
        <Field label="AWS Region">
          <input value={state.region} onChange={(e) => set({ region: e.target.value })} placeholder="us-east-1" className={inputCls} />
        </Field>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3">
            <Field label="Method">
              <Select value={state.method} onChange={(v) => set({ method: v })} options={METHOD_OPTIONS} />
            </Field>
            <Field label="Auth Type">
              <Select
                value={state.authType}
                onChange={(v) => set({ authType: v, genericRows: reseedIfFieldSetChanged(state.provider, v) })}
                options={AUTH_TYPE_OPTIONS}
              />
            </Field>
          </div>
          <Field label="Auth Header">
            <input value={state.authHeader} onChange={(e) => set({ authHeader: e.target.value })} placeholder="Authorization" className={inputCls} />
          </Field>
        </>
      )}
      <Field label="Timeout (seconds)">
        <input type="number" min="1" value={state.timeoutSeconds} onChange={(e) => set({ timeoutSeconds: e.target.value })} className={inputCls} />
      </Field>

      <div className="border-t border-[var(--border)] pt-4">
        <h4 className="text-sm font-medium mb-2">Credentials</h4>
        <p className="text-xs text-[var(--text-secondary)] mb-3">
          {isBedrock
            ? "Bedrock signs requests with AWS SigV4 — awsAccessKeyId/awsSecretAccessKey (and optionally awsSessionToken) below, or leave empty to fall back to the ambient AWS credential chain."
            : isBasic
            ? "Basic auth sends username:password, base64-encoded, in the auth header."
            : "Most providers just need apiKey. Ollama and other unauthenticated endpoints don't need a secret at all."}
        </p>
        <SecretModeSelector
          mode={state.secretMode}
          onChange={(m) => set({ secretMode: m, secretModeTouched: true })}
          existingSecrets={existingSecrets}
          existingName={state.existingSecretName}
          onExistingChange={(v) => set({ existingSecretName: v, secretModeTouched: true, secretUpdateExpanded: false })}
          allowNone={true}
          secretKind="fixed"
          rows={state.genericRows}
          onRowsChange={(rows) => set({ genericRows: rows })}
          fields={secretFields}
          updateExpanded={state.secretUpdateExpanded}
          onToggleUpdateExpanded={() => set({ secretUpdateExpanded: !state.secretUpdateExpanded })}
        />
        {!state.secretModeTouched && state.secretMode === "existing" && state.existingSecretName && (
          <p className="text-xs text-[var(--success)] mt-1">
            Found an existing secret named "{state.existingSecretName}" — reusing it. Pick "Create new secret" below to make a different one instead.
          </p>
        )}
        {state.secretMode === "new" && (
          <div className="mt-3 space-y-3">
            <Field label="Secret name">
              <input value={state.newSecretName} onChange={(e) => set({ newSecretName: e.target.value, secretNameTouched: true })} className={inputCls} />
            </Field>
            <window.Sentinel.SecretFieldsEditor mode="fixed" rows={state.genericRows} onRowsChange={(rows) => set({ genericRows: rows })} fields={secretFields} />
          </div>
        )}
      </div>
    </div>
  );
}

function DataSourceForm({ state, setState, existingSecrets }) {
  const set = (patch) => setState((s) => ({ ...s, ...patch }));
  const isMCP = state.type === "mcp";
  return (
    <div className="space-y-4">
      <Field label="Name">
        <input value={state.name} onChange={(e) => set(nameChangePatch(state, e.target.value, existingSecrets))} disabled={state.editing} placeholder="my-datasource" className={`${inputCls} disabled:opacity-60`} />
      </Field>
      <Field label="Type">
        <Select value={state.type} onChange={(v) => set({ type: v })} options={DATASOURCE_TYPE_OPTIONS} />
      </Field>
      {isMCP ? (
        <>
          <Field label="Transport">
            <Select value={state.transport} onChange={(v) => set({ transport: v })} options={TRANSPORT_OPTIONS} />
          </Field>
          <Field label="Endpoint">
            <input value={state.endpoint} onChange={(e) => set({ endpoint: e.target.value })} placeholder="http://127.0.0.1:9102/mcp" className={`${inputCls} font-mono`} />
          </Field>
        </>
      ) : (
        <>
          <Field label="Host">
            <input value={state.host} onChange={(e) => set({ host: e.target.value })} placeholder="127.0.0.1:5432" className={inputCls} />
          </Field>
          <Field label="Database (optional)">
            <input value={state.database} onChange={(e) => set({ database: e.target.value })} className={inputCls} />
          </Field>
        </>
      )}

      <div className="border-t border-[var(--border)] pt-4">
        <h4 className="text-sm font-medium mb-2">Credentials</h4>
        <p className="text-xs text-[var(--text-secondary)] mb-3">Optional — only needed if the MCP server (or host) requires authentication.</p>
        <SecretModeSelector
          mode={state.secretMode}
          onChange={(m) => set({ secretMode: m, secretModeTouched: true })}
          existingSecrets={existingSecrets}
          existingName={state.existingSecretName}
          onExistingChange={(v) => set({ existingSecretName: v, secretModeTouched: true, secretUpdateExpanded: false })}
          allowNone={true}
          secretKind="typed"
          typed={state.typedFields}
          onTypedChange={(t) => set({ typedFields: t })}
          updateExpanded={state.secretUpdateExpanded}
          onToggleUpdateExpanded={() => set({ secretUpdateExpanded: !state.secretUpdateExpanded })}
        />
        {!state.secretModeTouched && state.secretMode === "existing" && state.existingSecretName && (
          <p className="text-xs text-[var(--success)] mt-1">
            Found an existing secret named "{state.existingSecretName}" — reusing it. Pick "Create new secret" below to make a different one instead.
          </p>
        )}
        {state.secretMode === "new" && (
          <div className="mt-3 space-y-3">
            <Field label="Secret name">
              <input value={state.newSecretName} onChange={(e) => set({ newSecretName: e.target.value, secretNameTouched: true })} className={inputCls} />
            </Field>
            <window.Sentinel.SecretFieldsEditor mode="typed" typed={state.typedFields} onTypedChange={(t) => set({ typedFields: t })} />
          </div>
        )}
      </div>
    </div>
  );
}

function ServiceAccountForm({ state, setState }) {
  const set = (patch) => setState((s) => ({ ...s, ...patch }));
  return (
    <div className="space-y-4">
      <Field label="Name">
        <input value={state.name} onChange={(e) => set({ name: e.target.value })} disabled={state.editing} placeholder="ci-bot" className={`${inputCls} disabled:opacity-60`} />
      </Field>
      <Field label="Description">
        <textarea
          value={state.description}
          onChange={(e) => set({ description: e.target.value })}
          rows={3}
          placeholder="What is this ServiceAccount used for?"
          className={`${inputCls} resize-y`}
        />
      </Field>
    </div>
  );
}

function PolicyBindingForm({ state, setState, existingServiceAccounts, existingPolicies }) {
  const set = (patch) => setState((s) => ({ ...s, ...patch }));
  return (
    <div className="space-y-4">
      <Field label="Name">
        <input value={state.name} onChange={(e) => set({ name: e.target.value })} disabled={state.editing} placeholder="bot-support-binding" className={`${inputCls} disabled:opacity-60`} />
      </Field>
      <Field label="Service Account">
        <Select
          value={state.serviceAccount}
          onChange={(v) => set({ serviceAccount: v })}
          options={[{ value: "", label: "— select a service account —" }, ...existingServiceAccounts.map((sa) => ({ value: sa.metadata.name }))]}
        />
      </Field>
      <Field label="Policy">
        <Select
          value={state.policy}
          onChange={(v) => set({ policy: v })}
          options={[{ value: "", label: "— select a policy —" }, ...existingPolicies.map((p) => ({ value: p.metadata.name }))]}
        />
      </Field>
    </div>
  );
}

// toolsForDataSource reads the selected DataSource's own spec.tools -- a
// flat array of bare name strings DatasourceController populates live from
// real MCP tools/list discovery (internal/resource/datasource.go's doc
// comment) for an MCP-connected DataSource.
//
// Returns a normalized {name} list so callers render tools uniformly.
function toolsForDataSource(existingDataSources, dsName) {
  const dataSource = (existingDataSources || []).find((d) => d.metadata.name === dsName);
  const specTools = (dataSource && dataSource.spec && dataSource.spec.tools) || [];
  return specTools.map((name) => ({ name }));
}

function toggleInArray(arr, value) {
  return arr.includes(value) ? arr.filter((v) => v !== value) : [...arr, value];
}

// DataSourceAccessRow is one entry of Policy.Spec.AllowedDataSources: pick a
// real DataSource, then check off which of its actual discovered Tools this
// Policy's role may call (allowedTools), with deniedTools as a collapsed
// "advanced" override list -- matches DataSourceAccess's shape exactly
// (internal/resource/policy.go).
function DataSourceAccessRow({ access, index, existingDataSources, onChange, onRemove }) {
  const [showDenied, setShowDenied] = React.useState(access.deniedTools.length > 0);
  const tools = toolsForDataSource(existingDataSources, access.name);
  return (
    <div className="border border-[var(--border)] rounded-lg p-3 space-y-2">
      <div className="flex items-center gap-2">
        <div className="flex-1">
          <Select
            value={access.name}
            onChange={(v) => onChange(index, { ...access, name: v, allowedTools: [], deniedTools: [] })}
            options={[{ value: "", label: "— select a data source —" }, ...existingDataSources.map((d) => ({ value: d.metadata.name }))]}
          />
        </div>
        <button
          type="button"
          onClick={() => onRemove(index)}
          className="p-2 rounded-lg text-[var(--text-secondary)] hover:text-[var(--error)] hover:bg-black/5 dark:hover:bg-white/5"
          aria-label="Remove"
        >
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" /></svg>
        </button>
      </div>
      {access.name && (
        tools.length === 0 ? (
          <p className="text-xs text-[var(--text-secondary)]">No tools discovered for this data source yet.</p>
        ) : (
          <>
            <div className="space-y-1">
              <span className="block text-xs text-[var(--text-secondary)]">Allowed Tools</span>
              {tools.map((t) => (
                <label key={t.name} className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={access.allowedTools.includes(t.name)}
                    onChange={() => onChange(index, { ...access, allowedTools: toggleInArray(access.allowedTools, t.name) })}
                  />
                  {t.name}
                </label>
              ))}
            </div>
            <button type="button" onClick={() => setShowDenied((v) => !v)} className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]">
              {showDenied ? "Hide" : "Show"} explicit denies
            </button>
            {showDenied && (
              <div className="space-y-1">
                <span className="block text-xs text-[var(--text-secondary)]">Denied Tools (overrides Allowed above)</span>
                {tools.map((t) => (
                  <label key={t.name} className="flex items-center gap-2 text-sm">
                    <input
                      type="checkbox"
                      checked={access.deniedTools.includes(t.name)}
                      onChange={() => onChange(index, { ...access, deniedTools: toggleInArray(access.deniedTools, t.name) })}
                    />
                    {t.name}
                  </label>
                ))}
              </div>
            )}
          </>
        )
      )}
    </div>
  );
}

function PolicyForm({ state, setState, existingDataSources }) {
  const set = (patch) => setState((s) => ({ ...s, ...patch }));
  const updateAccess = (index, next) => {
    const rows = state.dataSourceAccess.slice();
    rows[index] = next;
    set({ dataSourceAccess: rows });
  };
  const removeAccess = (index) => set({ dataSourceAccess: state.dataSourceAccess.filter((_, i) => i !== index) });
  const addAccess = () => set({ dataSourceAccess: [...state.dataSourceAccess, { name: "", allowedTools: [], deniedTools: [] }] });

  return (
    <div className="space-y-4">
      <Field label="Name">
        <input value={state.name} onChange={(e) => set({ name: e.target.value })} disabled={state.editing} placeholder="support-policy" className={`${inputCls} disabled:opacity-60`} />
      </Field>
      <Field label="Role">
        <input value={state.role} onChange={(e) => set({ role: e.target.value })} placeholder="support" className={inputCls} />
      </Field>
      <div className="border-t border-[var(--border)] pt-4">
        <h4 className="text-sm font-medium mb-2">Data Source Access</h4>
        <div className="space-y-3">
          {state.dataSourceAccess.map((access, i) => (
            <DataSourceAccessRow
              key={i}
              access={access}
              index={i}
              existingDataSources={existingDataSources}
              onChange={updateAccess}
              onRemove={removeAccess}
            />
          ))}
        </div>
        <button type="button" onClick={addAccess} className="mt-2 text-xs px-2.5 py-1.5 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5">
          + Add data source
        </button>
      </div>
    </div>
  );
}

function secretRefValue(state) {
  if (state.secretMode === "existing") return state.existingSecretName;
  if (state.secretMode === "new") return state.newSecretName;
  return "";
}

// buildProviderObject/buildDataSourceObject start from a *copy of the spec
// this resource already had* (state.initialSpec, {} for a brand-new
// resource) rather than building a spec from scratch, so any field the
// form doesn't have a UI for survives a save untouched. This matters
// concretely for DataSource.Spec.Tools -- populated by DatasourceController
// after live MCP tools/list discovery, not something a user sets (see
// internal/resource/datasource.go's doc comment) -- rebuilding the spec
// from scratch would silently wipe it back to empty on every edit made
// through this form, and DatasourceController reads it, not just writes it
// (see internal/dataplane/service.go's Plan, which offers Spec.Tools-backed
// MCP tools to the LLM). The same principle protects any other field this
// form doesn't yet model, current or future.
function buildProviderObject(state) {
  const spec = { ...state.initialSpec };
  spec.provider = state.provider;
  spec.model = state.model;
  spec.endpoint = state.endpoint;
  const ref = secretRefValue(state);
  if (ref) spec.secretRef = ref; else delete spec.secretRef;
  if (state.provider === "bedrock") {
    if (state.region) spec.region = state.region; else delete spec.region;
    delete spec.method;
    delete spec.authType;
    delete spec.authHeader;
  } else {
    spec.method = state.method;
    spec.authType = state.authType;
    spec.authHeader = state.authHeader;
    delete spec.region;
  }
  if (state.timeoutSeconds) spec.timeoutSeconds = Number(state.timeoutSeconds); else delete spec.timeoutSeconds;
  return { apiVersion: "sentinel.io/v1", kind: "LLMProvider", metadata: { name: state.name }, spec };
}

function buildDataSourceObject(state) {
  const spec = { ...state.initialSpec };
  spec.type = state.type;
  if (state.type === "mcp") {
    spec.transport = state.transport;
    spec.endpoint = state.endpoint;
    delete spec.host;
    delete spec.database;
  } else {
    spec.host = state.host;
    if (state.database) spec.database = state.database; else delete spec.database;
    delete spec.transport;
    delete spec.endpoint;
  }
  const ref = secretRefValue(state);
  if (ref) spec.secretRef = ref; else delete spec.secretRef;
  // spec.tools is deliberately never touched here -- see the doc comment
  // above; it passes through from state.initialSpec untouched.
  return { apiVersion: "sentinel.io/v1", kind: "DataSource", metadata: { name: state.name }, spec };
}

function buildPolicyObject(state) {
  const spec = { ...state.initialSpec };
  spec.role = state.role;
  // Rows with no DataSource picked yet are in-progress UI state, not real
  // access grants -- dropped rather than saved as an empty allowedTools
  // stanza matching every datasource (see internal/policy's "default" scan
  // fallback for an empty datasource name).
  spec.allowedDataSources = state.dataSourceAccess
    .filter((d) => d.name)
    .map((d) => ({ name: d.name, allowedTools: d.allowedTools, deniedTools: d.deniedTools }));
  return { apiVersion: "sentinel.io/v1", kind: "Policy", metadata: { name: state.name }, spec };
}

function buildServiceAccountObject(state) {
  const spec = { ...state.initialSpec };
  spec.description = state.description;
  return { apiVersion: "sentinel.io/v1", kind: "ServiceAccount", metadata: { name: state.name }, spec };
}

function buildPolicyBindingObject(state) {
  const spec = { ...state.initialSpec };
  spec.serviceAccount = state.serviceAccount;
  spec.policy = state.policy;
  return { apiVersion: "sentinel.io/v1", kind: "PolicyBinding", metadata: { name: state.name }, spec };
}

// hasRealSecretInput reports whether the user actually typed something into
// the credential editor (generic rows or typed fields), as opposed to it
// just sitting at its untouched default (e.g. a seeded-but-empty "apiKey"
// row). Used to gate whether "existing" mode's rotate/update section turns
// into an actual Secret apply -- an empty submission would overwrite this
// secret's real stored data with nothing (see SecretModeSelector's
// rotate/update warning), so silence here has to mean "don't touch it".
function hasRealSecretInput(state) {
  if (state.secretKind === "fixed" || state.secretKind === "generic") return state.genericRows.some((r) => r.key.trim() && r.value);
  return Object.values(state.typedFields).some((v) => v);
}

function buildSecretObject(state) {
  if (state.secretMode === "new") {
    const spec = (state.secretKind === "fixed" || state.secretKind === "generic") ? { data: secretDataFromRows(state.genericRows) } : { ...state.typedFields };
    return { apiVersion: "sentinel.io/v1", kind: "Secret", metadata: { name: state.newSecretName }, spec };
  }
  if (state.secretMode === "existing" && state.existingSecretName && state.secretUpdateExpanded && hasRealSecretInput(state)) {
    // Whole-secret replace, not a merge -- see SecretModeSelector's warning
    // text for why (Secrets are write-only, so there's nothing to merge
    // with client-side; the server doesn't merge either, see applyResource
    // in internal/apiserver/resources.go).
    const spec = (state.secretKind === "fixed" || state.secretKind === "generic") ? { data: secretDataFromRows(state.genericRows) } : { ...state.typedFields };
    return { apiVersion: "sentinel.io/v1", kind: "Secret", metadata: { name: state.existingSecretName }, spec };
  }
  return null;
}

function initialStateFor(plural, initialResource) {
  const spec = (initialResource && initialResource.spec) || {};
  const name = (initialResource && initialResource.metadata && initialResource.metadata.name) || "";
  const editing = !!initialResource;

  // Policies/ServiceAccounts/PolicyBindings never pair with a Secret --
  // none of the secretMode/genericRows/typedFields machinery below applies
  // to them, so they get their own minimal state shape instead of a
  // `common` object full of fields they'll never read.
  if (plural === "policies") {
    return {
      editing,
      name,
      initialSpec: { ...spec },
      role: spec.role || "",
      dataSourceAccess:
        spec.allowedDataSources && spec.allowedDataSources.length
          ? spec.allowedDataSources.map((d) => ({
              name: d.name || "",
              allowedTools: d.allowedTools || [],
              deniedTools: d.deniedTools || [],
            }))
          : [{ name: "", allowedTools: [], deniedTools: [] }],
    };
  }
  if (plural === "serviceaccounts") {
    return { editing, name, initialSpec: { ...spec }, description: spec.description || "" };
  }
  if (plural === "policybindings") {
    return {
      editing,
      name,
      initialSpec: { ...spec },
      serviceAccount: spec.serviceAccount || "",
      policy: spec.policy || "",
    };
  }

  const hadSecretRef = !!spec.secretRef;
  const common = {
    editing,
    name,
    // initialSpec is what buildProviderObject/buildDataSourceObject start
    // from and merge onto (see their doc comment) -- a snapshot taken once
    // at mount, so it reflects what this resource had before any edits
    // made in this form, regardless of what the form itself does or
    // doesn't have a field for.
    initialSpec: { ...spec },
    secretMode: hadSecretRef ? "existing" : "new",
    existingSecretName: spec.secretRef || "",
    newSecretName: name ? `${name}-secret` : "",
    // secretNameTouched tracks whether the user has directly edited the
    // "Secret name" field -- until they do, it stays auto-derived from
    // Name as it's typed (see the Name field's onChange in ProviderForm/
    // DataSourceForm below). Without this, creating a resource means
    // typing a Name *after* newSecretName was already computed once here
    // at mount (still "" for a brand-new resource) -- it would silently
    // stay blank and Save would fail with a confusing "New secret needs a
    // name" the user never told to happen.
    secretNameTouched: false,
    // secretModeTouched tracks whether the user has made an explicit
    // choice about which secret to use -- until they do, nameChangePatch
    // (see above) is free to auto-select an existing "<name>-secret" match
    // as Name is typed, without fighting a choice the user already made.
    secretModeTouched: false,
    // secretUpdateExpanded toggles "existing" mode's collapsed
    // rotate/update section (see SecretModeSelector) -- collapsed by
    // default so simply referencing an existing secret, the common case,
    // never shows a credential editor at all.
    secretUpdateExpanded: false,
    genericRows: defaultSecretRowsFor(spec.provider || "openai", spec.authType || "Bearer"),
    typedFields: {},
    secretKind: plural === "providers" ? "fixed" : "typed",
  };
  if (plural === "providers") {
    return {
      ...common,
      provider: spec.provider || "openai",
      model: spec.model || "",
      endpoint: spec.endpoint || "",
      method: spec.method || "POST",
      authType: spec.authType || "Bearer",
      authHeader: spec.authHeader || "Authorization",
      timeoutSeconds: spec.timeoutSeconds || 60,
      region: spec.region || "",
    };
  }
  return {
    ...common,
    type: spec.type || "mcp",
    transport: spec.transport || "http",
    endpoint: spec.endpoint || "",
    host: spec.host || "",
    database: spec.database || "",
  };
}

// RESOURCE_BUILDERS/hasSecretPairing let ResourceFormModal stay one shared
// component across every Kind on it instead of forking into near-duplicate
// modals: Providers/DataSources always pair with a Secret (see
// LLMProviderSpec.SecretRef/DataSourceSpec.SecretRef) and get the
// SecretModeSelector machinery; Policies/ServiceAccounts/PolicyBindings
// don't, so that machinery (secretMode/genericRows/etc., see
// initialStateFor) simply isn't in their state at all. PIIPolicy/Secret
// stay on ResourceEditorModal's plain JSON editor -- their fields
// don't reference other live resources the way Policy's AllowedDataSources
// or PolicyBinding's ServiceAccount/Policy do, so a picker wouldn't add much.
const RESOURCE_BUILDERS = {
  providers: buildProviderObject,
  datasources: buildDataSourceObject,
  policies: buildPolicyObject,
  serviceaccounts: buildServiceAccountObject,
  policybindings: buildPolicyBindingObject,
};

window.Sentinel.ResourceFormModal = function ResourceFormModal({
  plural, kindLabel, initialResource,
  existingSecrets, existingServiceAccounts, existingPolicies, existingDataSources,
  onSave, onClose, onSwitchToJSON,
}) {
  const [state, setState] = React.useState(() => initialStateFor(plural, initialResource));
  const [error, setError] = React.useState("");
  const [saving, setSaving] = React.useState(false);

  const hasSecretPairing = plural === "providers" || plural === "datasources";
  const resourceObj = RESOURCE_BUILDERS[plural](state);
  const secretObj = hasSecretPairing ? buildSecretObject(state) : null;
  const yamlPreview = React.useMemo(() => {
    try {
      const docs = [window.jsyaml.dump(resourceObj)];
      if (secretObj) docs.unshift(window.jsyaml.dump(secretObj));
      return docs.join("---\n");
    } catch (err) {
      return `# preview unavailable: ${err.message}`;
    }
  }, [state]);

  const handleSave = async () => {
    if (!state.name.trim()) {
      setError("Name is required");
      return;
    }
    if (hasSecretPairing) {
      if (state.secretMode === "existing" && !state.existingSecretName) {
        setError("Select an existing secret, or switch to \"Create new secret\" / \"No secret\"");
        return;
      }
      if (state.secretMode === "new" && !state.newSecretName.trim()) {
        setError("New secret needs a name");
        return;
      }
    }
    if (plural === "policybindings") {
      if (!state.serviceAccount) {
        setError("Select a Service Account");
        return;
      }
      if (!state.policy) {
        setError("Select a Policy");
        return;
      }
    }
    setSaving(true);
    setError("");
    try {
      await onSave(resourceObj, secretObj);
    } catch (err) {
      setError(err.message);
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 bg-black/50 flex items-center justify-center z-50 px-4" onClick={onClose}>
      <div
        className="bg-[var(--sidebar-bg)] border border-[var(--border)] rounded-xl w-full max-w-4xl h-[85vh] flex flex-col"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-4 h-12 border-b border-[var(--border)] shrink-0">
          <span className="text-sm font-semibold">{state.editing ? `Edit ${kindLabel} "${state.name}"` : `New ${kindLabel}`}</span>
          <button onClick={onClose} className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5" aria-label="Close">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" /></svg>
          </button>
        </div>

        <div className="flex-1 flex overflow-hidden">
          <div className="w-1/2 overflow-y-auto p-4 border-r border-[var(--border)]">
            {plural === "providers" ? (
              <ProviderForm state={state} setState={setState} existingSecrets={existingSecrets} />
            ) : plural === "datasources" ? (
              <DataSourceForm state={state} setState={setState} existingSecrets={existingSecrets} />
            ) : plural === "policies" ? (
              <PolicyForm state={state} setState={setState} existingDataSources={existingDataSources} />
            ) : plural === "serviceaccounts" ? (
              <ServiceAccountForm state={state} setState={setState} />
            ) : (
              <PolicyBindingForm state={state} setState={setState} existingServiceAccounts={existingServiceAccounts} existingPolicies={existingPolicies} />
            )}
          </div>
          <div className="w-1/2 overflow-y-auto p-4 bg-black/20 dark:bg-black/30">
            <div className="flex items-center justify-between mb-2">
              <span className="text-xs font-medium text-[var(--text-secondary)]">YAML preview</span>
              {secretObj && <span className="text-xs text-[var(--text-secondary)]">Secret + {kindLabel}</span>}
            </div>
            <pre className="text-xs font-mono whitespace-pre-wrap break-all">{yamlPreview}</pre>
          </div>
        </div>

        <div className="flex items-center justify-between px-4 h-14 border-t border-[var(--border)] shrink-0">
          <div>
            {error && <p className="text-sm text-[var(--error)]">{error}</p>}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button onClick={() => onSwitchToJSON(resourceObj)} className="text-xs px-2.5 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 text-[var(--text-secondary)]">
              Edit as JSON instead
            </button>
            <button onClick={onClose} className="text-sm px-3 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5">Cancel</button>
            <button onClick={handleSave} disabled={saving} className="text-sm px-3 py-1.5 rounded-lg bg-blue-600 text-white disabled:opacity-50">
              {saving ? "Saving…" : "Save"}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
