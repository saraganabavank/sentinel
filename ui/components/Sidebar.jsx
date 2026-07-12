window.Sentinel = window.Sentinel || {};

const GROUP_ORDER = ["Today", "Yesterday", "Previous 7 days", "Older"];

function ConversationRow({ conversation, active, onSelect, onDelete, onRename }) {
  const [renaming, setRenaming] = React.useState(false);
  const [title, setTitle] = React.useState(conversation.title);

  const commitRename = () => {
    setRenaming(false);
    const trimmed = title.trim();
    if (trimmed && trimmed !== conversation.title) onRename(trimmed);
  };

  return (
    <div
      onClick={() => !renaming && onSelect(conversation.id)}
      className={`group flex items-center gap-2 px-3 py-2 rounded-lg cursor-pointer text-sm ${
        active ? "bg-black/10 dark:bg-white/10" : "hover:bg-black/5 dark:hover:bg-white/5"
      }`}
    >
      {renaming ? (
        <input
          autoFocus
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          onBlur={commitRename}
          onKeyDown={(e) => {
            if (e.key === "Enter") commitRename();
            if (e.key === "Escape") setRenaming(false);
          }}
          onClick={(e) => e.stopPropagation()}
          className="flex-1 bg-transparent outline-none border-b border-blue-500"
        />
      ) : (
        <span className="flex-1 truncate">{conversation.title || "New chat"}</span>
      )}
      <div className="hidden group-hover:flex items-center gap-1 shrink-0">
        <button
          onClick={(e) => {
            e.stopPropagation();
            setRenaming(true);
          }}
          className="p-1 rounded hover:bg-black/10 dark:hover:bg-white/10"
          aria-label="Rename"
        >
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none">
            <path d="M12 20h9M16.5 3.5a2.1 2.1 0 013 3L7 19l-4 1 1-4L16.5 3.5z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
        <button
          onClick={(e) => {
            e.stopPropagation();
            onDelete(conversation.id);
          }}
          className="p-1 rounded hover:bg-black/10 dark:hover:bg-white/10"
          aria-label="Delete"
        >
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none">
            <path d="M3 6h18M8 6V4a2 2 0 012-2h4a2 2 0 012 2v2m3 0v14a2 2 0 01-2 2H7a2 2 0 01-2-2V6h14z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </button>
      </div>
    </div>
  );
}

window.Sentinel.Sidebar = function Sidebar({ grouped, activeId, onSelect, onDelete, onRename, onNewChat, identity, onOpenSettings, onOpenResources, onLogout, mobileOpen, onCloseMobile }) {
  const body = (
    <div className="w-[260px] h-full bg-[var(--sidebar-bg)] flex flex-col shrink-0">
      <div className="p-2">
        <button
          onClick={onNewChat}
          className="w-full flex items-center gap-2 px-3 py-2.5 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5 text-sm font-medium transition-colors"
        >
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none">
            <path d="M12 5v14M5 12h14" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
          New chat
        </button>
      </div>

      <div className="flex-1 overflow-y-auto px-2 py-1 space-y-3">
        {GROUP_ORDER.map((label) => {
          const items = grouped[label] || [];
          if (items.length === 0) return null;
          return (
            <div key={label}>
              <h4 className="px-3 text-xs font-medium text-[var(--text-secondary)] mb-1">{label}</h4>
              <div className="space-y-0.5">
                {items.map((c) => (
                  <ConversationRow
                    key={c.id}
                    conversation={c}
                    active={c.id === activeId}
                    onSelect={onSelect}
                    onDelete={onDelete}
                    onRename={(title) => onRename(c.id, title)}
                  />
                ))}
              </div>
            </div>
          );
        })}
      </div>

      <div className="border-t border-[var(--border)] p-3">
        <div className="flex items-center gap-2 mb-2">
          <div className="w-7 h-7 rounded-full bg-blue-600 flex items-center justify-center text-xs font-semibold text-white shrink-0">
            {identity ? identity.subject.charAt(0).toUpperCase() : "?"}
          </div>
          <div className="min-w-0 flex-1">
            <div className="text-sm font-medium truncate">{identity ? identity.subject : "—"}</div>
            <div className="text-xs text-[var(--text-secondary)] truncate">{identity ? identity.tenant : ""}</div>
          </div>
        </div>
        {identity && identity.roles && (
          <div className="flex flex-wrap gap-1 mb-2">
            {identity.roles.map((r) => (
              <window.Sentinel.RoleBadge key={r} role={r} />
            ))}
          </div>
        )}
        <button
          onClick={onOpenResources}
          className="w-full flex items-center justify-center gap-1.5 text-sm px-2 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 mb-1"
        >
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none">
            <ellipse cx="12" cy="5" rx="8" ry="3" stroke="currentColor" strokeWidth="2" />
            <path d="M4 5v6c0 1.66 3.58 3 8 3s8-1.34 8-3V5M4 11v6c0 1.66 3.58 3 8 3s8-1.34 8-3v-6" stroke="currentColor" strokeWidth="2" />
          </svg>
          Resources
        </button>
        <div className="flex gap-1">
          <button onClick={onOpenSettings} className="flex-1 flex items-center justify-center gap-1.5 text-sm px-2 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none">
              <path d="M12 15a3 3 0 100-6 3 3 0 000 6z" stroke="currentColor" strokeWidth="2" />
              <path d="M19.4 15a1.65 1.65 0 00.33 1.82l.06.06a2 2 0 11-2.83 2.83l-.06-.06a1.65 1.65 0 00-1.82-.33 1.65 1.65 0 00-1 1.51V21a2 2 0 11-4 0v-.09a1.65 1.65 0 00-1-1.51 1.65 1.65 0 00-1.82.33l-.06.06a2 2 0 11-2.83-2.83l.06-.06a1.65 1.65 0 00.33-1.82 1.65 1.65 0 00-1.51-1H3a2 2 0 110-4h.09a1.65 1.65 0 001.51-1 1.65 1.65 0 00-.33-1.82l-.06-.06a2 2 0 112.83-2.83l.06.06a1.65 1.65 0 001.82.33H9a1.65 1.65 0 001-1.51V3a2 2 0 114 0v.09a1.65 1.65 0 001 1.51 1.65 1.65 0 001.82-.33l.06-.06a2 2 0 112.83 2.83l-.06.06a1.65 1.65 0 00-.33 1.82V9a1.65 1.65 0 001.51 1H21a2 2 0 110 4h-.09a1.65 1.65 0 00-1.51 1z" stroke="currentColor" strokeWidth="1.5" />
            </svg>
            Settings
          </button>
          <button onClick={onLogout} className="flex-1 flex items-center justify-center gap-1.5 text-sm px-2 py-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none">
              <path d="M9 21H5a2 2 0 01-2-2V5a2 2 0 012-2h4M16 17l5-5-5-5M21 12H9" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            Logout
          </button>
        </div>
      </div>
    </div>
  );

  return (
    <>
      <div className="hidden md:block h-full">{body}</div>
      {mobileOpen && (
        <div className="fixed inset-0 z-40 md:hidden">
          <div className="absolute inset-0 bg-black/50" onClick={onCloseMobile} />
          <div className="absolute inset-y-0 left-0" onClick={(e) => e.stopPropagation()}>
            {body}
          </div>
        </div>
      )}
    </>
  );
};
