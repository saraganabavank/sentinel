window.Sentinel = window.Sentinel || {};

// ADAPTED FROM SPEC: Sentinel has no username/password login endpoint — no
// password is ever stored anywhere in the system (see internal/auth; a
// BcryptHasher/PasswordHasher existed early on but was removed as unused).
// Every request authenticates with a bearer JWT, minted out-of-band by
// `sentinelctl token issue` or auto-written to ~/.sentinel/config.yaml when
// sentinel-server starts. So instead of a password field, this screen asks
// for that token directly and validates it via GET /v1/whoami — the same
// check `sentinelctl login` performs.
window.Sentinel.LoginScreen = function LoginScreen({ onLogin, error, status }) {
  const [tokenInput, setTokenInput] = React.useState("");

  const handleSubmit = (e) => {
    e.preventDefault();
    if (!tokenInput.trim()) return;
    onLogin(tokenInput);
  };

  return (
    <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] text-[var(--text-primary)] px-4">
      <div className="w-full max-w-sm">
        <div className="flex flex-col items-center mb-8">
          <div className="w-12 h-12 rounded-xl bg-blue-600 flex items-center justify-center text-xl font-bold mb-3">S</div>
          <h1 className="text-xl font-semibold">Sentinel</h1>
          <p className="text-sm text-[var(--text-secondary)] mt-1">AI Governance Platform</p>
        </div>

        <form onSubmit={handleSubmit} className="bg-[var(--sidebar-bg)] border border-[var(--border)] rounded-xl p-6 space-y-4">
          <div>
            <label className="block text-sm font-medium mb-1.5">Access token</label>
            <textarea
              className="w-full h-24 resize-none rounded-lg bg-[var(--input-bg)] border border-[var(--border)] px-3 py-2 text-sm font-mono focus:outline-none focus:ring-2 focus:ring-blue-600"
              placeholder="Paste the bearer token from `sentinelctl token issue` or ~/.sentinel/config.yaml"
              value={tokenInput}
              onChange={(e) => setTokenInput(e.target.value)}
              autoFocus
            />
            <p className="text-xs text-[var(--text-secondary)] mt-1.5">
              No accounts are created here — an administrator issues your token with{" "}
              <code className="bg-black/20 dark:bg-white/10 rounded px-1">sentinelctl token issue</code>.
            </p>
          </div>

          {error && (
            <div className="text-sm text-red-400 bg-red-500/10 border border-red-500/30 rounded-lg px-3 py-2">{error}</div>
          )}

          <button
            type="submit"
            disabled={status === "validating" || !tokenInput.trim()}
            className="w-full rounded-lg bg-blue-600 hover:bg-blue-500 disabled:bg-gray-600 disabled:cursor-not-allowed text-white font-medium py-2 transition-colors"
          >
            {status === "validating" ? "Signing in…" : "Sign in"}
          </button>
        </form>
      </div>
    </div>
  );
};
