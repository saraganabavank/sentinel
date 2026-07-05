window.Sentinel = window.Sentinel || {};

const STATUS_DOT = {
  Ready: "bg-green-500",
  Degraded: "bg-red-500",
  AuthenticationFailed: "bg-red-500",
  PolicyRejected: "bg-red-500",
  Pending: "bg-yellow-400 animate-pulse",
  Connecting: "bg-yellow-400 animate-pulse",
};

window.Sentinel.StatusDot = function StatusDot({ phase }) {
  return <span className={`inline-block w-2 h-2 rounded-full ${STATUS_DOT[phase] || "bg-gray-400"}`} title={phase} />;
};

window.Sentinel.ProviderBadge = function ProviderBadge({ provider, compact }) {
  if (!provider) return null;
  const phase = provider.status && provider.status.phase;
  return (
    <span className="inline-flex items-center gap-2">
      <window.Sentinel.StatusDot phase={phase} />
      <span className="font-medium">{provider.metadata && provider.metadata.name}</span>
      {!compact && (
        <span className="text-xs px-1.5 py-0.5 rounded bg-black/10 dark:bg-white/10 text-[var(--text-secondary)]">
          {provider.spec && provider.spec.provider}
        </span>
      )}
    </span>
  );
};

const ROLE_COLORS = {
  admin: "bg-purple-600/20 text-purple-300 border-purple-600/40",
  auditor: "bg-yellow-500/20 text-yellow-300 border-yellow-500/40",
  support: "bg-blue-600/20 text-blue-300 border-blue-600/40",
  viewer: "bg-gray-500/20 text-gray-300 border-gray-500/40",
};

window.Sentinel.RoleBadge = function RoleBadge({ role }) {
  const cls = ROLE_COLORS[role] || ROLE_COLORS.viewer;
  return <span className={`text-xs px-2 py-0.5 rounded-full border ${cls}`}>{role}</span>;
};
