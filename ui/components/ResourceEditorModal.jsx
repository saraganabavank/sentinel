window.Sentinel = window.Sentinel || {};

// ResourceEditorModal edits one resource as JSON — not YAML — deliberately:
// the server's apply endpoint already accepts JSON (it's a YAML subset, see
// internal/apiserver/resources.go's applyResource doc comment), so this
// avoids pulling in a YAML parser CDN dependency just for the UI when
// `sentinelctl edit`/`apply -f` already cover the YAML workflow from the
// terminal. A bare <textarea> with JSON.stringify(obj, null, 2) is good
// enough for a v1 admin surface.
window.Sentinel.ResourceEditorModal = function ResourceEditorModal({ title, initialObject, originalName, hint, onSave, onClose }) {
  const [text, setText] = React.useState(() => JSON.stringify(initialObject, null, 2));
  const [error, setError] = React.useState("");
  const [saving, setSaving] = React.useState(false);

  const handleSave = async () => {
    let parsed;
    try {
      parsed = JSON.parse(text);
    } catch (err) {
      setError(`Invalid JSON: ${err.message}`);
      return;
    }
    const name = parsed.metadata && parsed.metadata.name;
    if (!name || !String(name).trim()) {
      setError("metadata.name is required");
      return;
    }
    // Mirrors sentinelctl edit's own name-immutability guard (see
    // cmd/sentinelctl/cmd/edit.go's peekMetadataName check): the server
    // identifies "the resource to update" purely by metadata.name, so a
    // changed name here would silently create a second resource instead of
    // renaming this one, leaving originalName's resource untouched.
    if (originalName && name !== originalName) {
      setError(
        `metadata.name is immutable: cannot rename "${originalName}" to "${name}" here — this would create a new resource and leave "${originalName}" untouched. Delete "${originalName}" and create a new resource named "${name}" instead.`
      );
      return;
    }
    setSaving(true);
    setError("");
    try {
      await onSave(parsed);
    } catch (err) {
      setError(err.message);
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 bg-black/50 flex items-center justify-center z-50 px-4" onClick={onClose}>
      <div
        className="bg-[var(--sidebar-bg)] border border-[var(--border)] rounded-xl w-full max-w-2xl max-h-[85vh] flex flex-col"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-4 h-12 border-b border-[var(--border)] shrink-0">
          <span className="text-sm font-semibold">{title}</span>
          <button onClick={onClose} className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5" aria-label="Close">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
              <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
            </svg>
          </button>
        </div>
        <div className="p-4 overflow-y-auto flex-1 flex flex-col gap-3">
          {hint && (
            <p className="text-xs text-[var(--text-secondary)] bg-black/10 dark:bg-white/5 rounded-lg px-3 py-2">{hint}</p>
          )}
          <textarea
            autoFocus
            spellCheck={false}
            value={text}
            onChange={(e) => setText(e.target.value)}
            className="w-full flex-1 min-h-[320px] rounded-lg bg-[var(--input-bg)] border border-[var(--border)] px-3 py-2 text-sm font-mono resize-y"
          />
          {error && <p className="text-sm text-[var(--error)] whitespace-pre-wrap">{error}</p>}
        </div>
        <div className="flex items-center justify-end gap-2 px-4 h-14 border-t border-[var(--border)] shrink-0">
          <button onClick={onClose} className="text-sm px-3 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5">
            Cancel
          </button>
          <button
            onClick={handleSave}
            disabled={saving}
            className="text-sm px-3 py-1.5 rounded-lg bg-blue-600 text-white disabled:opacity-50"
          >
            {saving ? "Saving…" : "Save"}
          </button>
        </div>
      </div>
    </div>
  );
};
