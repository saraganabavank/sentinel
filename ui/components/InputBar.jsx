window.Sentinel = window.Sentinel || {};

function ProviderDropdown({ providers, selected, onSelect }) {
  const [open, setOpen] = React.useState(false);
  const ref = React.useRef(null);

  React.useEffect(() => {
    function onClickOutside(e) {
      if (ref.current && !ref.current.contains(e.target)) setOpen(false);
    }
    document.addEventListener("mousedown", onClickOutside);
    return () => document.removeEventListener("mousedown", onClickOutside);
  }, []);

  const selectedProvider = providers.find((p) => p.metadata.name === selected);

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        className="flex items-center gap-2 text-sm px-3 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
      >
        {selectedProvider ? (
          <window.Sentinel.ProviderBadge provider={selectedProvider} compact />
        ) : (
          <span className="text-[var(--text-secondary)]">Select provider</span>
        )}
        <svg width="12" height="12" viewBox="0 0 12 12" className="text-[var(--text-secondary)]">
          <path d="M2 4l4 4 4-4" stroke="currentColor" strokeWidth="1.5" fill="none" />
        </svg>
      </button>
      {open && (
        <div className="absolute bottom-full mb-2 left-0 w-64 bg-[var(--sidebar-bg)] border border-[var(--border)] rounded-lg shadow-xl py-1 z-20">
          {providers.length === 0 && <div className="px-3 py-2 text-sm text-[var(--text-secondary)]">No active providers</div>}
          {providers.map((p) => (
            <button
              key={p.metadata.name}
              onClick={() => {
                onSelect(p.metadata.name);
                setOpen(false);
              }}
              className="w-full text-left px-3 py-2 text-sm hover:bg-black/5 dark:hover:bg-white/5 flex items-center justify-between"
            >
              <window.Sentinel.ProviderBadge provider={p} />
              <span className="text-xs text-[var(--text-secondary)]">{p.spec.model}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

window.Sentinel.InputBar = function InputBar({ providers, selectedProvider, onSelectProvider, onSend, loading, onStop, initialValue, autoFocusToken }) {
  const [value, setValue] = React.useState(initialValue || "");
  const textareaRef = React.useRef(null);

  React.useEffect(() => {
    if (textareaRef.current) textareaRef.current.focus();
  }, [autoFocusToken]);

  React.useEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    el.style.height = "auto";
    const lineHeight = 24;
    const maxHeight = lineHeight * 6;
    el.style.height = Math.min(el.scrollHeight, maxHeight) + "px";
  }, [value]);

  const handleKeyDown = (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  };

  const submit = () => {
    const trimmed = value.trim();
    if (!trimmed || loading) return;
    onSend(trimmed);
    setValue("");
  };

  const noProviders = providers.length === 0;

  return (
    <div className="px-4 pb-4 pt-2">
      <div className="max-w-3xl mx-auto">
        {noProviders && (
          <div className="text-sm text-yellow-400 bg-yellow-500/10 border border-yellow-500/30 rounded-lg px-3 py-2 mb-2">
            No active providers. Contact your administrator.
          </div>
        )}
        <div className="flex items-end gap-2 bg-[var(--input-bg)] border border-[var(--border)] rounded-2xl px-2 py-2">
          <ProviderDropdown providers={providers} selected={selectedProvider} onSelect={onSelectProvider} />
          <div className="w-px self-stretch bg-[var(--border)] my-1" />
          <textarea
            ref={textareaRef}
            className="flex-1 resize-none bg-transparent outline-none text-[15px] leading-6 py-1.5 px-2 max-h-36 placeholder:text-[var(--text-secondary)]"
            rows={1}
            placeholder="Ask Sentinel anything about your data..."
            value={value}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={handleKeyDown}
          />
          <button
            type="button"
            onClick={loading ? onStop : submit}
            disabled={!loading && (noProviders || !value.trim())}
            className={`shrink-0 w-9 h-9 rounded-full flex items-center justify-center transition-colors ${
              loading
                ? "bg-[var(--text-primary)] text-[var(--bg)]"
                : value.trim() && !noProviders
                ? "bg-blue-600 hover:bg-blue-500 text-white"
                : "bg-black/10 dark:bg-white/10 text-[var(--text-secondary)] cursor-not-allowed"
            }`}
          >
            {loading ? (
              <svg width="12" height="12" viewBox="0 0 12 12"><rect width="12" height="12" rx="2" fill="currentColor" /></svg>
            ) : (
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                <path d="M12 19V5M5 12l7-7 7 7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            )}
          </button>
        </div>
        <p className="text-xs text-center text-[var(--text-secondary)] mt-2">
          Sentinel may mask sensitive information based on your role. All queries are audited.
        </p>
      </div>
    </div>
  );
};
