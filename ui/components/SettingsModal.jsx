window.Sentinel = window.Sentinel || {};

function ProfileTab({ identity }) {
  return (
    <div className="space-y-5">
      <div className="grid grid-cols-3 gap-2 text-sm">
        <span className="text-[var(--text-secondary)]">Username</span>
        <span className="col-span-2 font-medium">{identity ? identity.subject : "—"}</span>
        <span className="text-[var(--text-secondary)]">Role</span>
        <span className="col-span-2">{identity && identity.roles ? identity.roles.map((r) => <window.Sentinel.RoleBadge key={r} role={r} />) : "—"}</span>
        <span className="text-[var(--text-secondary)]">Tenant</span>
        <span className="col-span-2 font-medium">{identity ? identity.tenant : "—"}</span>
      </div>

      <div className="border-t border-[var(--border)] pt-4">
        <h4 className="text-sm font-medium mb-2">Change password</h4>
        <p className="text-xs text-[var(--text-secondary)] mb-3">
          Sentinel authenticates with bearer tokens only — there is no password to change here. Ask an administrator to issue a
          new token with <code className="bg-black/20 dark:bg-white/10 rounded px-1">sentinelctl token issue</code> if you need
          one.
        </p>
        <div className="space-y-2 opacity-50 pointer-events-none">
          <input disabled placeholder="Current password" className="w-full rounded-lg bg-[var(--input-bg)] border border-[var(--border)] px-3 py-2 text-sm" />
          <input disabled placeholder="New password" className="w-full rounded-lg bg-[var(--input-bg)] border border-[var(--border)] px-3 py-2 text-sm" />
          <button disabled className="rounded-lg bg-blue-600 text-white text-sm px-3 py-1.5">Save</button>
        </div>
      </div>
    </div>
  );
}

function AppearanceTab({ settings, onChange }) {
  return (
    <div className="space-y-5">
      <div>
        <h4 className="text-sm font-medium mb-2">Theme</h4>
        <div className="flex gap-2">
          {["dark", "light"].map((t) => (
            <button
              key={t}
              onClick={() => onChange({ ...settings, theme: t })}
              className={`px-3 py-1.5 rounded-lg text-sm border ${
                settings.theme === t ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"
              }`}
            >
              {t === "dark" ? "Dark" : "Light"}
            </button>
          ))}
        </div>
      </div>
      <div>
        <h4 className="text-sm font-medium mb-2">Font size</h4>
        <div className="flex gap-2">
          {["small", "medium", "large"].map((s) => (
            <button
              key={s}
              onClick={() => onChange({ ...settings, fontSize: s })}
              className={`px-3 py-1.5 rounded-lg text-sm border capitalize ${
                settings.fontSize === s ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"
              }`}
            >
              {s}
            </button>
          ))}
        </div>
      </div>
      <label className="flex items-center justify-between text-sm">
        <span>Show metadata under responses</span>
        <input
          type="checkbox"
          checked={settings.showMetadata}
          onChange={(e) => onChange({ ...settings, showMetadata: e.target.checked })}
          className="w-4 h-4"
        />
      </label>
    </div>
  );
}

function ProvidersTab({ providers, loading, refresh }) {
  React.useEffect(() => {
    const id = setInterval(refresh, 30000);
    return () => clearInterval(id);
  }, [refresh]);

  return (
    <div>
      <div className="flex items-center justify-between mb-2">
        <span className="text-xs text-[var(--text-secondary)]">Refreshes every 30s</span>
        <button onClick={refresh} className="text-xs px-2 py-1 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5">
          {loading ? "Refreshing…" : "Refresh now"}
        </button>
      </div>
      <table className="w-full text-sm">
        <thead>
          <tr className="text-left text-[var(--text-secondary)] border-b border-[var(--border)]">
            <th className="pb-1.5 font-normal">Name</th>
            <th className="pb-1.5 font-normal">Type</th>
            <th className="pb-1.5 font-normal">Model</th>
            <th className="pb-1.5 font-normal">Status</th>
          </tr>
        </thead>
        <tbody>
          {providers.map((p) => (
            <tr key={p.metadata.name} className="border-b border-[var(--border)]/50">
              <td className="py-1.5">{p.metadata.name}</td>
              <td className="py-1.5">{p.spec.provider}</td>
              <td className="py-1.5">{p.spec.model}</td>
              <td className="py-1.5">
                <window.Sentinel.StatusDot phase={p.status.phase} /> <span className="ml-1">{p.status.phase}</span>
              </td>
            </tr>
          ))}
          {providers.length === 0 && (
            <tr>
              <td colSpan={4} className="py-3 text-center text-[var(--text-secondary)]">
                No active providers
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

window.Sentinel.SettingsModal = function SettingsModal({ identity, settings, onChangeSettings, providers, providersLoading, refreshProviders, onClose }) {
  const [tab, setTab] = React.useState("profile");
  const tabs = [
    { id: "profile", label: "Profile" },
    { id: "appearance", label: "Appearance" },
    { id: "providers", label: "Providers" },
  ];

  return (
    <div className="fixed inset-0 bg-black/50 flex items-center justify-center z-50 px-4" onClick={onClose}>
      <div
        className="bg-[var(--sidebar-bg)] border border-[var(--border)] rounded-xl w-full max-w-lg max-h-[80vh] flex flex-col"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-4 h-12 border-b border-[var(--border)] shrink-0">
          <span className="text-sm font-semibold">Settings</span>
          <button onClick={onClose} className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
              <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
            </svg>
          </button>
        </div>
        <div className="flex border-b border-[var(--border)] px-4 shrink-0">
          {tabs.map((t) => (
            <button
              key={t.id}
              onClick={() => setTab(t.id)}
              className={`px-3 py-2 text-sm border-b-2 -mb-px transition-colors ${
                tab === t.id ? "border-blue-500 text-[var(--text-primary)]" : "border-transparent text-[var(--text-secondary)]"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
        <div className="p-4 overflow-y-auto">
          {tab === "profile" && <ProfileTab identity={identity} />}
          {tab === "appearance" && <AppearanceTab settings={settings} onChange={onChangeSettings} />}
          {tab === "providers" && <ProvidersTab providers={providers} loading={providersLoading} refresh={refreshProviders} />}
        </div>
      </div>
    </div>
  );
};
