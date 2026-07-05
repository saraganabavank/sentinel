// useAuth manages the bearer token Sentinel actually authenticates with.
//
// IMPORTANT ADAPTATION: Sentinel has no username/password login endpoint —
// there is no password storage anywhere in the system (internal/auth only
// ever validates a pre-issued JWT). A token is minted out-of-band, either by
// an operator running `sentinelctl token issue`, or automatically written
// to ~/.sentinel/config.yaml when sentinel-server starts (see
// cmd/sentinel-server/main.go's writeClientConfig). So "signing in" here
// means pasting that token in, which this hook then validates against
// GET /v1/whoami — the same validation `sentinelctl login` performs.
window.Sentinel = window.Sentinel || {};

window.Sentinel.useAuth = function useAuth() {
  const [token, setToken] = React.useState(() => localStorage.getItem("sentinel_token") || "");
  const [identity, setIdentity] = React.useState(null);
  const [status, setStatus] = React.useState("idle"); // idle | validating | ready | error
  const [error, setError] = React.useState("");

  const validate = React.useCallback(async (candidateToken) => {
    setStatus("validating");
    setError("");
    if (!candidateToken || window.Sentinel.jwt.isExpired(candidateToken)) {
      setStatus("error");
      setError("Your session has expired. Please sign in again.");
      return false;
    }
    try {
      const resp = await fetch("/v1/whoami", {
        headers: { Authorization: `Bearer ${candidateToken}` },
      });
      if (!resp.ok) {
        setStatus("error");
        setError(resp.status === 401 ? "Your session has expired. Please sign in again." : "Could not reach Sentinel.");
        return false;
      }
      const data = await resp.json();
      setIdentity(data);
      setStatus("ready");
      return true;
    } catch (err) {
      setStatus("error");
      setError("Could not reach Sentinel. Check that the server is running.");
      return false;
    }
  }, []);

  React.useEffect(() => {
    if (token) {
      validate(token);
    } else {
      setStatus("idle");
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const login = React.useCallback(
    async (candidateToken) => {
      const trimmed = candidateToken.trim();
      const ok = await validate(trimmed);
      if (ok) {
        localStorage.setItem("sentinel_token", trimmed);
        setToken(trimmed);
      }
      return ok;
    },
    [validate]
  );

  const logout = React.useCallback(() => {
    localStorage.removeItem("sentinel_token");
    setToken("");
    setIdentity(null);
    setStatus("idle");
  }, []);

  return { token, identity, status, error, login, logout };
};
