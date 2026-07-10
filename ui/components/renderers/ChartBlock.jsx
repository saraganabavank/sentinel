window.Sentinel = window.Sentinel || {};

// Renders a ```chart-json fenced block. Accepts either a full Chart.js
// config body ({ type, data, options }) or the simpler { type, labels,
// values, label } shape an LLM is more likely to produce for a single
// series -- both map onto the same new Chart(...) call.
window.Sentinel.ChartBlock = function ChartBlock({ spec }) {
  const canvasRef = React.useRef(null);
  const chartRef = React.useRef(null);

  React.useEffect(() => {
    if (!window.Chart || !canvasRef.current || !spec) return;
    const type = spec.type || "bar";
    const config = spec.data
      ? { type, data: spec.data, options: { responsive: true, maintainAspectRatio: false, ...spec.options } }
      : {
          type,
          data: {
            labels: spec.labels || [],
            datasets: [{ label: spec.label || "", data: spec.values || [] }],
          },
          options: { responsive: true, maintainAspectRatio: false, ...spec.options },
        };
    chartRef.current = new window.Chart(canvasRef.current, config);
    return () => {
      if (chartRef.current) chartRef.current.destroy();
    };
  }, [spec]);

  if (!spec || !spec.type) {
    return <div className="my-2 text-xs text-red-400">Invalid chart-json block.</div>;
  }
  if (!window.Chart) {
    return <div className="my-2 text-xs text-[var(--text-secondary)]">Chart.js failed to load.</div>;
  }

  return (
    <div className="my-2 rounded-lg border border-[var(--border)] p-3 bg-black/10" style={{ height: 280 }}>
      <canvas ref={canvasRef} />
    </div>
  );
};
