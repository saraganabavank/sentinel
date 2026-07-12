window.Sentinel = window.Sentinel || {};

// PasswordField is a plain text input that defaults to masked
// (type="password") with an eye/eye-off toggle button, the same pattern
// every login form uses — reused everywhere ResourceFormModal collects a
// credential value (apiKey, awsSecretAccessKey, token, clientKey, password).
window.Sentinel.PasswordField = function PasswordField({ value, onChange, placeholder, autoFocus }) {
  const [visible, setVisible] = React.useState(false);
  return (
    <div className="relative">
      <input
        type={visible ? "text" : "password"}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        autoFocus={autoFocus}
        autoComplete="off"
        className="w-full rounded-lg bg-[var(--input-bg)] border border-[var(--border)] pl-3 pr-9 py-2 text-sm font-mono"
      />
      <button
        type="button"
        onClick={() => setVisible((v) => !v)}
        className="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
        aria-label={visible ? "Hide value" : "Show value"}
        tabIndex={-1}
      >
        {visible ? (
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none">
            <path d="M17.94 17.94A10.94 10.94 0 0112 20c-7 0-11-8-11-8a20.3 20.3 0 015.06-5.94M9.9 4.24A10.94 10.94 0 0112 4c7 0 11 8 11 8a20.4 20.4 0 01-3.22 4.44M14.12 14.12a3 3 0 11-4.24-4.24" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            <path d="M1 1l22 22" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
        ) : (
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none">
            <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            <circle cx="12" cy="12" r="3" stroke="currentColor" strokeWidth="2" />
          </svg>
        )}
      </button>
    </div>
  );
};

function Field({ label, children }) {
  return (
    <label className="block">
      <span className="block text-xs text-[var(--text-secondary)] mb-1">{label}</span>
      {children}
    </label>
  );
}

const inputCls = "w-full rounded-lg bg-[var(--input-bg)] border border-[var(--border)] px-3 py-2 text-sm";

// SecretFieldsEditor collects the credential material for a *new* Secret,
// in one of three shapes matching resource.SecretSpec (see
// internal/resource/secret.go), all written to Secret.spec.data unless noted:
//
//   mode="fixed" -- a locked set of labeled fields (fields: [{key, label,
//   mask}]) instead of freeform key/value rows -- exactly the keys
//   ProviderController.resolveCredential reads for the currently-selected
//   LLMProvider kind (see ResourceFormModal.jsx's secretFieldsForProvider),
//   so a provider that only needs apiKey shows one field, and Bedrock shows
//   its three AWS fields, instead of a generic add-your-own-key editor
//   someone could mistype.
//
//   mode="generic" -- an editable key/value list with arbitrary keys, for
//   anything not driven by a known field set.
//
//   mode="typed" -- authType + the typed token/clientCert/clientKey/
//   username/password fields, which is what MCP DataSource credential
//   resolution reads. clientCert is deliberately a plain (unmasked)
//   textarea: SecretSpec.String()'s own redaction comment notes a client
//   certificate isn't itself secret, only its private key (clientKey) is.
window.Sentinel.SecretFieldsEditor = function SecretFieldsEditor({ mode, rows, onRowsChange, fields, typed, onTypedChange }) {
  if (mode === "fixed") {
    const valueFor = (key) => {
      const row = rows.find((r) => r.key === key);
      return row ? row.value : "";
    };
    const setValue = (key, value) => {
      const next = rows.filter((r) => r.key !== key);
      next.push({ key, value });
      onRowsChange(next);
    };
    return (
      <div className="space-y-3">
        {fields.map((f) => (
          <Field key={f.key} label={f.label}>
            {f.mask === false ? (
              <input value={valueFor(f.key)} onChange={(e) => setValue(f.key, e.target.value)} className={inputCls} />
            ) : (
              <window.Sentinel.PasswordField value={valueFor(f.key)} onChange={(v) => setValue(f.key, v)} />
            )}
          </Field>
        ))}
      </div>
    );
  }

  if (mode === "generic") {
    const updateRow = (i, patch) => {
      const next = rows.slice();
      next[i] = { ...next[i], ...patch };
      onRowsChange(next);
    };
    const removeRow = (i) => onRowsChange(rows.filter((_, idx) => idx !== i));
    const addRow = () => onRowsChange([...rows, { key: "", value: "" }]);
    return (
      <div className="space-y-2">
        {rows.map((row, i) => (
          <div key={i} className="flex gap-2 items-start">
            <input
              value={row.key}
              onChange={(e) => updateRow(i, { key: e.target.value })}
              placeholder="key (e.g. apiKey)"
              className={`${inputCls} w-[40%] font-mono`}
            />
            <div className="flex-1">
              <window.Sentinel.PasswordField value={row.value} onChange={(v) => updateRow(i, { value: v })} placeholder="value" />
            </div>
            <button
              type="button"
              onClick={() => removeRow(i)}
              className="p-2 rounded-lg text-[var(--text-secondary)] hover:text-[var(--error)] hover:bg-black/5 dark:hover:bg-white/5"
              aria-label="Remove"
            >
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" /></svg>
            </button>
          </div>
        ))}
        <button type="button" onClick={addRow} className="text-xs px-2.5 py-1.5 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5">
          + Add field
        </button>
      </div>
    );
  }

  // mode === "typed"
  const authType = typed.authType || "";
  return (
    <div className="space-y-3">
      <Field label="Auth Type">
        <select value={authType} onChange={(e) => onTypedChange({ ...typed, authType: e.target.value })} className={inputCls}>
          <option value="">— none —</option>
          <option value="jwt">JWT</option>
          <option value="oauth">OAuth</option>
          <option value="mtls">mTLS</option>
          <option value="apikey">API Key</option>
          <option value="basic">Basic</option>
        </select>
      </Field>
      {(authType === "jwt" || authType === "oauth" || authType === "apikey") && (
        <Field label="Token">
          <window.Sentinel.PasswordField value={typed.token || ""} onChange={(v) => onTypedChange({ ...typed, token: v })} placeholder="token value" />
        </Field>
      )}
      {authType === "mtls" && (
        <>
          <Field label="Client Certificate (not secret — stored as plain text)">
            <textarea
              value={typed.clientCert || ""}
              onChange={(e) => onTypedChange({ ...typed, clientCert: e.target.value })}
              placeholder="-----BEGIN CERTIFICATE-----"
              rows={4}
              className={`${inputCls} font-mono resize-y`}
            />
          </Field>
          <Field label="Client Key">
            <window.Sentinel.PasswordField value={typed.clientKey || ""} onChange={(v) => onTypedChange({ ...typed, clientKey: v })} placeholder="private key" />
          </Field>
        </>
      )}
      {authType === "basic" && (
        <>
          <Field label="Username">
            <input value={typed.username || ""} onChange={(e) => onTypedChange({ ...typed, username: e.target.value })} className={inputCls} />
          </Field>
          <Field label="Password">
            <window.Sentinel.PasswordField value={typed.password || ""} onChange={(v) => onTypedChange({ ...typed, password: v })} placeholder="password" />
          </Field>
        </>
      )}
    </div>
  );
};

window.Sentinel.FormField = Field;
window.Sentinel.formInputCls = inputCls;
