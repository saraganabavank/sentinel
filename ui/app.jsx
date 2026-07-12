const DEFAULT_SETTINGS = { theme: "dark", fontSize: "medium", showMetadata: true };

function loadSettings() {
  try {
    const raw = localStorage.getItem("sentinel_settings");
    return raw ? { ...DEFAULT_SETTINGS, ...JSON.parse(raw) } : DEFAULT_SETTINGS;
  } catch (err) {
    return DEFAULT_SETTINGS;
  }
}

function metadataFromResponse(response, provider) {
  const m = response.metadata || {};
  return {
    queryType: m.query_type,
    classifiedBy: m.classified_by,
    classifyConfidence: m.classify_confidence,
    classifyReasoning: m.classify_reasoning,
    toolUsed: response.tool,
    dataSource: m.mcp_source,
    provider,
    entitiesTokenized: m.entities_tokenized,
    vaultPurged: m.vault_purged,
    masked: response.masked,
    latencyMs: response.latencyMs,
  };
}

function uuid() {
  if (window.crypto && window.crypto.randomUUID) return window.crypto.randomUUID();
  return Math.random().toString(36).slice(2) + Date.now().toString(36);
}

function App() {
  const auth = window.Sentinel.useAuth();
  const api = window.Sentinel.useSentinelAPI(auth.token);
  const resourcesApi = window.Sentinel.useResources(auth.token);
  const conv = window.Sentinel.useConversations();
  const providersState = window.Sentinel.useProviders(api, auth.token);

  const [settings, setSettings] = React.useState(loadSettings);
  const [selectedProvider, setSelectedProvider] = React.useState("");
  const [loading, setLoading] = React.useState(false);
  const [auditOpen, setAuditOpen] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [view, setView] = React.useState("chat"); // chat | resources
  const [mobileSidebarOpen, setMobileSidebarOpen] = React.useState(false);
  const abortRef = React.useRef(null);

  // Apply theme + font size to <html> so CSS variables in index.html pick
  // them up, and persist settings across reloads.
  React.useEffect(() => {
    document.documentElement.dataset.theme = settings.theme;
    document.documentElement.dataset.fontSize = settings.fontSize;
    localStorage.setItem("sentinel_settings", JSON.stringify(settings));
  }, [settings]);

  // Default to the first Ready provider once the list loads, unless the
  // active conversation already remembers one it used before.
  React.useEffect(() => {
    if (selectedProvider) return;
    if (conv.activeConversation && conv.activeConversation.provider) {
      setSelectedProvider(conv.activeConversation.provider);
      return;
    }
    if (providersState.providers.length > 0) {
      setSelectedProvider(providersState.providers[0].metadata.name);
    }
  }, [providersState.providers, conv.activeConversation]);

  if (auth.status !== "ready") {
    return <window.Sentinel.LoginScreen onLogin={auth.login} error={auth.error} status={auth.status} />;
  }

  const handleNewChat = () => {
    const id = conv.newConversation(selectedProvider);
    conv.setActiveId(id);
    setMobileSidebarOpen(false);
    setView("chat");
  };

  const handleSelectConversation = (id) => {
    conv.setActiveId(id);
    setMobileSidebarOpen(false);
    setView("chat");
  };

  const ensureConversation = () => {
    if (conv.activeConversation) return conv.activeConversation.id;
    const id = conv.newConversation(selectedProvider);
    conv.setActiveId(id);
    return id;
  };

  const sendMessage = async (prompt) => {
    const conversationId = ensureConversation();
    const userMessage = { id: uuid(), role: "user", content: prompt, timestamp: new Date().toISOString(), userInitial: (auth.identity.subject || "U").charAt(0).toUpperCase() };
    conv.appendMessage(conversationId, userMessage);
    conv.setConversationProvider(conversationId, selectedProvider);

    setLoading(true);
    const controller = new AbortController();
    abortRef.current = controller;
    try {
      const response = await api.ask(prompt, selectedProvider, { signal: controller.signal });
      conv.appendMessage(conversationId, {
        id: uuid(),
        role: "assistant",
        content: response.answer,
        timestamp: new Date().toISOString(),
        metadata: metadataFromResponse(response, selectedProvider),
      });
    } catch (err) {
      if (err.name !== "AbortError") {
        conv.appendMessage(conversationId, {
          id: uuid(),
          role: "error",
          content: err.message,
          timestamp: new Date().toISOString(),
          retryPrompt: prompt,
        });
      }
    } finally {
      setLoading(false);
      abortRef.current = null;
    }
  };

  const handleStop = () => {
    if (abortRef.current) abortRef.current.abort();
  };

  const handleRetry = (message) => {
    sendMessage(message.retryPrompt);
  };

  const messages = conv.activeConversation ? conv.activeConversation.messages : [];
  const lastAssistantMessage = [...messages].reverse().find((m) => m.role === "assistant") || null;

  return (
    <div className="h-screen w-screen flex overflow-hidden bg-[var(--bg)] text-[var(--text-primary)]" style={{ fontSize: "var(--font-size)" }}>
      <window.Sentinel.Sidebar
        grouped={conv.grouped}
        activeId={conv.activeId}
        onSelect={handleSelectConversation}
        onDelete={conv.deleteConversation}
        onRename={conv.renameConversation}
        onNewChat={handleNewChat}
        identity={auth.identity}
        onOpenSettings={() => setSettingsOpen(true)}
        onOpenResources={() => {
          setView("resources");
          setMobileSidebarOpen(false);
        }}
        onLogout={auth.logout}
        mobileOpen={mobileSidebarOpen}
        onCloseMobile={() => setMobileSidebarOpen(false)}
      />

      {view === "resources" ? (
        <window.Sentinel.ResourcesView api={resourcesApi} onBack={() => setView("chat")} />
      ) : (
        <>
          <window.Sentinel.ChatArea
            conversation={conv.activeConversation}
            identity={auth.identity}
            providers={providersState.providers}
            selectedProvider={selectedProvider}
            onSelectProvider={setSelectedProvider}
            onSend={sendMessage}
            loading={loading}
            onStop={handleStop}
            onRetry={handleRetry}
            showMetadata={settings.showMetadata}
            auditOpen={auditOpen}
            onToggleAudit={() => setAuditOpen((o) => !o)}
            onOpenSidebar={() => setMobileSidebarOpen(true)}
          />

          {auditOpen && (
            <div className="hidden lg:block w-[280px] shrink-0">
              <window.Sentinel.AuditPanel message={lastAssistantMessage} onClose={() => setAuditOpen(false)} />
            </div>
          )}
        </>
      )}

      {settingsOpen && (
        <window.Sentinel.SettingsModal
          identity={auth.identity}
          settings={settings}
          onChangeSettings={setSettings}
          providers={providersState.providers}
          providersLoading={providersState.loading}
          refreshProviders={providersState.refresh}
          onClose={() => setSettingsOpen(false)}
        />
      )}
    </div>
  );
}

const root = ReactDOM.createRoot(document.getElementById("root"));
root.render(<App />);
