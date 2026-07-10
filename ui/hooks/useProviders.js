window.Sentinel = window.Sentinel || {};

// pollMs: 0 disables polling (fetch once on mount / token change). The
// settings modal's Providers tab passes a 30s interval per spec; the main
// input bar just needs the list once.
window.Sentinel.useProviders = function useProviders(api, token, pollMs = 0) {
  const [providers, setProviders] = React.useState([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");
  // Belt-and-suspenders against any future re-render storm re-triggering
  // this effect faster than the network can respond: skip a call while one
  // is already in flight, and never start another within 1s of the last one
  // finishing. Caps request rate outright instead of relying solely on
  // refresh/api having a stable identity (see useSentinelAPI.js, whose
  // object used to be recreated every render and drove this into
  // ERR_INSUFFICIENT_RESOURCES).
  const inFlightRef = React.useRef(false);
  const lastFetchAtRef = React.useRef(0);

  const refresh = React.useCallback(async () => {
    if (!token || inFlightRef.current || Date.now() - lastFetchAtRef.current < 1000) return;
    inFlightRef.current = true;
    setLoading(true);
    try {
      const list = await api.listProviders();
      setProviders(list);
      setError("");
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
      inFlightRef.current = false;
      lastFetchAtRef.current = Date.now();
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
