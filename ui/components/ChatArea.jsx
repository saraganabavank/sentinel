window.Sentinel = window.Sentinel || {};

const SUGGESTED_PROMPTS = [
  "Show failed transactions in last 10 hours",
  "What is AML compliance?",
  "Summarize suspicious activity for branch BRN042",
  "Explain KYC requirements",
];

window.Sentinel.ChatArea = function ChatArea({
  conversation,
  identity,
  providers,
  selectedProvider,
  onSelectProvider,
  onSend,
  loading,
  onStop,
  onRetry,
  showMetadata,
  auditOpen,
  onToggleAudit,
  onOpenSidebar,
}) {
  const scrollRef = React.useRef(null);
  const messages = conversation ? conversation.messages : [];

  React.useEffect(() => {
    if (scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [messages.length, loading]);

  const firstName = (identity && identity.subject) || "there";

  return (
    <div className="flex-1 flex flex-col min-w-0 bg-[var(--chat-bg)]">
      <div className="h-12 flex items-center justify-between px-4 border-b border-[var(--border)] shrink-0">
        <button className="md:hidden p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5" onClick={onOpenSidebar} aria-label="Open sidebar">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
            <path d="M4 6h16M4 12h16M4 18h16" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
        </button>
        <span className="text-sm font-medium truncate">{conversation ? conversation.title : "New chat"}</span>
        <button
          onClick={onToggleAudit}
          className={`p-1.5 rounded-lg transition-colors ${auditOpen ? "bg-blue-600/20 text-blue-400" : "hover:bg-black/5 dark:hover:bg-white/5"}`}
          title="Audit transparency"
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
            <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2" />
            <path d="M12 8h.01M11 12h1v4h1" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
        </button>
      </div>

      {messages.length === 0 ? (
        <div className="flex-1 flex flex-col items-center justify-center px-4">
          <h1 className="text-2xl font-semibold mb-2">Hello, {firstName}</h1>
          <p className="text-[var(--text-secondary)] mb-8">How can I help you today?</p>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 max-w-lg w-full">
            {SUGGESTED_PROMPTS.map((prompt) => (
              <button
                key={prompt}
                onClick={() => onSend(prompt)}
                className="text-left text-sm px-4 py-3 rounded-xl border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
              >
                {prompt}
              </button>
            ))}
          </div>
        </div>
      ) : (
        <div ref={scrollRef} className="flex-1 overflow-y-auto px-4">
          <div className="max-w-3xl mx-auto py-6 space-y-6">
            {messages.map((m) => (
              <window.Sentinel.Message
                key={m.id}
                message={m}
                showMetadata={showMetadata}
                onRetry={m.role === "error" ? () => onRetry(m) : undefined}
              />
            ))}
            {loading && <window.Sentinel.TypingIndicator />}
          </div>
        </div>
      )}

      <window.Sentinel.InputBar
        providers={providers}
        selectedProvider={selectedProvider}
        onSelectProvider={onSelectProvider}
        onSend={onSend}
        loading={loading}
        onStop={onStop}
        autoFocusToken={conversation ? conversation.id : "empty"}
      />
    </div>
  );
};
