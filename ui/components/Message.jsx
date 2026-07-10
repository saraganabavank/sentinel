window.Sentinel = window.Sentinel || {};

function metadataSummary(message) {
  const meta = message.metadata;
  if (!meta) return null;
  const parts = [];
  if (meta.queryType) parts.push(`Query type: ${meta.queryType}`);
  if (meta.toolUsed) parts.push(`Tool: ${meta.toolUsed}`);
  if (meta.provider) parts.push(`Provider: ${meta.provider}`);
  if (typeof meta.entitiesTokenized === "number" && meta.entitiesTokenized > 0) {
    parts.push(`${meta.entitiesTokenized} entit${meta.entitiesTokenized === 1 ? "y" : "ies"} masked`);
  }
  if (parts.length === 0) return null;
  return parts.join("  •  ");
}

window.Sentinel.Message = function Message({ message, onRetry, showMetadata }) {
  if (message.role === "error") {
    return (
      <div className="flex justify-start">
        <div className="max-w-2xl w-full border border-red-500/40 bg-red-500/10 rounded-xl px-4 py-3">
          <p className="text-sm text-red-300">{message.content}</p>
          {onRetry && (
            <button
              onClick={onRetry}
              className="mt-2 text-xs font-medium text-red-200 hover:text-white bg-red-500/20 hover:bg-red-500/30 rounded-md px-2.5 py-1 transition-colors"
            >
              Try again
            </button>
          )}
        </div>
      </div>
    );
  }

  const isUser = message.role === "user";

  return (
    <div className={`flex ${isUser ? "justify-end" : "justify-start"}`}>
      <div className={`flex gap-3 max-w-2xl ${isUser ? "flex-row-reverse" : ""}`}>
        <div
          className={`shrink-0 w-7 h-7 rounded-full flex items-center justify-center text-xs font-semibold ${
            isUser ? "bg-blue-600 text-white" : "bg-[var(--sidebar-bg)] border border-[var(--border)] text-[var(--text-primary)]"
          }`}
        >
          {isUser ? (message.userInitial || "U") : "S"}
        </div>
        <div className="min-w-0">
          <div
            className={`rounded-2xl px-4 py-2.5 text-[15px] leading-relaxed ${
              isUser ? "bg-[var(--user-msg-bg)] text-[var(--text-primary)]" : "text-[var(--text-primary)]"
            }`}
          >
            {isUser ? <p className="whitespace-pre-wrap">{message.content}</p> : window.Sentinel.Renderer.render(message.content, message.id)}
          </div>
          {!isUser && showMetadata && metadataSummary(message) && (
            <div className="border-t border-[var(--border)] mt-1.5 pt-1.5 px-1 text-xs text-[var(--text-secondary)]">
              {metadataSummary(message)}
            </div>
          )}
          {!isUser && message.reasoning && (
            <details className="mt-1.5 px-1 text-xs text-[var(--text-secondary)]">
              <summary className="cursor-pointer select-none hover:text-[var(--text-primary)]">Reasoning</summary>
              <div className="mt-1.5 pl-2 border-l-2 border-[var(--border)]">
                {window.Sentinel.Renderer.render(message.reasoning, `${message.id}-reasoning`)}
              </div>
            </details>
          )}
          {!isUser && Array.isArray(message.sources) && message.sources.length > 0 && (
            <details className="mt-1.5 px-1 text-xs text-[var(--text-secondary)]">
              <summary className="cursor-pointer select-none hover:text-[var(--text-primary)]">Sources ({message.sources.length})</summary>
              <ul className="mt-1.5 pl-4 list-disc space-y-1">
                {message.sources.map((s, i) => (
                  <li key={i}>
                    {s.url ? (
                      <a href={s.url} target="_blank" rel="noopener noreferrer" className="text-blue-400 hover:underline">
                        {s.title || s.url}
                      </a>
                    ) : (
                      s.title || String(s)
                    )}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </div>
      </div>
    </div>
  );
};

window.Sentinel.TypingIndicator = function TypingIndicator() {
  return (
    <div className="flex justify-start">
      <div className="flex gap-3">
        <div className="shrink-0 w-7 h-7 rounded-full flex items-center justify-center text-xs font-semibold bg-[var(--sidebar-bg)] border border-[var(--border)]">
          S
        </div>
        <div className="flex items-center gap-1 px-4 py-2.5">
          <span className="w-1.5 h-1.5 rounded-full bg-[var(--text-secondary)] animate-bounce [animation-delay:-0.3s]" />
          <span className="w-1.5 h-1.5 rounded-full bg-[var(--text-secondary)] animate-bounce [animation-delay:-0.15s]" />
          <span className="w-1.5 h-1.5 rounded-full bg-[var(--text-secondary)] animate-bounce" />
        </div>
      </div>
    </div>
  );
};
