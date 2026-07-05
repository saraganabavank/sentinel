window.Sentinel = window.Sentinel || {};

// pollMs: 0 disables polling (fetch once on mount / token change). The
// settings modal's Providers tab passes a 30s interval per spec; the main
// input bar just needs the list once.
window.Sentinel.useProviders = function useProviders(api, token, pollMs = 0) {
  const [providers, setProviders] = React.useState([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  const refresh = React.useCallback(async () => {
    if (!token) return;
    setLoading(true);
    try {
      const list = await api.listProviders();
      setProviders(list);
      setError("");
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }, [api, token]);

  React.useEffect(() => {
    refresh();
    if (!pollMs) return;
    const id = setInterval(refresh, pollMs);
    return () => clearInterval(id);
  }, [refresh, pollMs]);

  return { providers, loading, error, refresh };
};
