window.Sentinel = window.Sentinel || {};

function Section({ title, children }) {
  return (
    <div className="mb-5">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--text-secondary)] mb-2">{title}</h3>
      <div className="space-y-1.5 text-sm">{children}</div>
    </div>
  );
}

function Row({ label, value }) {
  if (value === null || value === undefined || value === "") return null;
  return (
    <div className="flex justify-between gap-2">
      <span className="text-[var(--text-secondary)]">{label}</span>
      <span className="text-right font-medium">{value}</span>
    </div>
  );
}

// AuditPanel shows every field the real /v1/ask response actually carries in
// its metadata map. Two things the spec asked for aren't tracked by the
// server today and are called out rather than faked: the specific masked
// field NAMES (only a count + boolean are available) and a tool-time vs.
// LLM-time latency breakdown (only total latency is available).
window.Sentinel.AuditPanel = function AuditPanel({ message, onClose }) {
  const meta = message && message.metadata;

  return (
    <div className="w-full h-full bg-[var(--sidebar-bg)] border-l border-[var(--border)] flex flex-col">
      <div className="h-12 flex items-center justify-between px-4 border-b border-[var(--border)] shrink-0">
        <span className="text-sm font-semibold">Audit transparency</span>
        <button onClick={onClose} className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5" aria-label="Close">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
            <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
        </button>
      </div>

      <div className="flex-1 overflow-y-auto px-4 py-4">
        {!meta ? (
          <p className="text-sm text-[var(--text-secondary)]">Send a message to see how Sentinel handled it.</p>
        ) : (
          <>
            <Section title="Query Analysis">
              <Row label="Type" value={meta.queryType} />
              <Row label="Classified by" value={meta.classifiedBy} />
              <Row label="Confidence" value={meta.classifyConfidence} />
              {meta.classifyReasoning && <p className="text-xs text-[var(--text-secondary)] mt-1">{meta.classifyReasoning}</p>}
            </Section>

            <Section title="Data Access">
              <Row label="Tool called" value={meta.toolUsed} />
              <Row label="Data source" value={meta.dataSource} />
              <Row label="Provider" value={meta.provider} />
            </Section>

            <Section title="Privacy">
              <Row label="Entities tokenized" value={meta.entitiesTokenized ?? 0} />
              <Row label="Response masked" value={meta.masked ? "Yes" : "No"} />
              <Row label="Vault purged" value={meta.vaultPurged ? "✓" : "—"} />
            </Section>

            <Section title="Performance">
              <Row label="Total time" value={typeof meta.latencyMs === "number" ? `${(meta.latencyMs / 1000).toFixed(2)}s` : null} />
              <p className="text-xs text-[var(--text-secondary)] mt-1">
                Tool-time / LLM-time breakdown isn't tracked by this server yet — only total latency is available.
              </p>
            </Section>
          </>
        )}
      </div>
    </div>
  );
};
