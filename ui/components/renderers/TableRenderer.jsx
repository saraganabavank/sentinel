// Generic, structured-data-driven table: sort/filter/paginate/export over
// an arbitrary set of columns + row objects (row[col] === cell value, one
// row object per record). Used both for structured_data.type === "table"
// sections and for markdown pipe-tables (see ui/utils/markdown.js) -- one
// implementation, so both places get sort/filter/badges/export for free.
//
// Cell rendering is entirely value-driven (never column-name-driven for
// badges/masking, since a status/masked value can show up in any column):
// a string matching a known status word becomes a colored badge, a masked
// or redacted string gets a lock/shield icon and is never expanded to a
// real value in a tooltip or anywhere else. Currency and fraud-score
// formatting *are* column-name-driven (there's no way to detect those from
// the value alone), matched case-insensitively against the column label.
window.Sentinel = window.Sentinel || {};

(function () {
  const ROWS_PER_PAGE = 10;

  const STATUS_BADGE = {
    SUCCESS: { cls: "bg-green-500/15 text-green-400 border-green-500/30", icon: "" },
    VERIFIED: { cls: "bg-green-500/15 text-green-400 border-green-500/30", icon: "" },
    LOW: { cls: "bg-green-500/15 text-green-400 border-green-500/30", icon: "" },
    FAILED: { cls: "bg-red-500/15 text-red-400 border-red-500/30", icon: "" },
    HIGH: { cls: "bg-red-500/15 text-red-400 border-red-500/30", icon: "" },
    PENDING: { cls: "bg-yellow-500/15 text-yellow-400 border-yellow-500/30", icon: "" },
    MEDIUM: { cls: "bg-yellow-500/15 text-yellow-400 border-yellow-500/30", icon: "" },
    SUSPICIOUS: { cls: "bg-orange-500/15 text-orange-400 border-orange-500/30", icon: "⚠ " },
  };

  function isMaskedValue(v) {
    return typeof v === "string" && v.startsWith("****");
  }
  function isRedactedValue(v) {
    return typeof v === "string" && (v === "[REDACTED]" || /_REDACTED\]$/.test(v));
  }
  function isStatusWord(v) {
    return typeof v === "string" && Object.prototype.hasOwnProperty.call(STATUS_BADGE, v.toUpperCase());
  }
  function isCurrencyColumn(col) {
    return /amount|balance|price/i.test(col);
  }
  function isFraudScoreColumn(col) {
    return /fraud.*score/i.test(col);
  }

  // formatINR renders 256000.5 as "₹2,56,000.50" -- Indian digit grouping:
  // the last 3 digits, then groups of 2 -- mirroring the same formatting
  // internal/response/visualizer.go does server-side for metric cards, so
  // amount columns in a table look the same as a balance in a card.
  function formatINR(amount) {
    const negative = amount < 0;
    const abs = Math.abs(amount);
    const whole = Math.floor(abs);
    const frac = Math.round((abs - whole) * 100);
    let wholeStr = String(whole);
    let grouped = wholeStr;
    if (wholeStr.length > 3) {
      const last3 = wholeStr.slice(-3);
      let rest = wholeStr.slice(0, -3);
      const parts = [];
      while (rest.length > 2) {
        parts.unshift(rest.slice(-2));
        rest = rest.slice(0, -2);
      }
      if (rest) parts.unshift(rest);
      parts.push(last3);
      grouped = parts.join(",");
    }
    return `${negative ? "-" : ""}₹${grouped}.${String(frac).padStart(2, "0")}`;
  }

  function compareValues(a, b) {
    const an = typeof a === "number" ? a : parseFloat(a);
    const bn = typeof b === "number" ? b : parseFloat(b);
    if (!Number.isNaN(an) && !Number.isNaN(bn) && a !== "" && b !== "" && a != null && b != null) {
      return an - bn;
    }
    return String(a ?? "").localeCompare(String(b ?? ""));
  }

  function StatusBadge({ value }) {
    const badge = STATUS_BADGE[value.toUpperCase()];
    return (
      <span className={`inline-flex items-center text-xs font-medium px-2 py-0.5 rounded-full border ${badge.cls}`}>
        {badge.icon}
        {value}
      </span>
    );
  }

  function MaskedCell({ value }) {
    if (isRedactedValue(value)) {
      return (
        <span className="inline-flex items-center gap-1 text-[var(--text-secondary)] italic" title="Protected">
          🛡 Protected
        </span>
      );
    }
    return (
      <span className="inline-flex items-center gap-1" title="Masked">
        🔒 {value}
      </span>
    );
  }

  function FraudBar({ value }) {
    const n = typeof value === "number" ? value : parseFloat(value);
    if (Number.isNaN(n)) return <span className="text-[var(--text-secondary)]">—</span>;
    const pct = Math.max(0, Math.min(1, n)) * 100;
    const color = n < 0.3 ? "#22c55e" : n < 0.7 ? "#eab308" : "#ef4444";
    return (
      <div className="flex items-center gap-2 min-w-[110px]">
        <div className="flex-1 h-1.5 rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
          <div className="h-full rounded-full" style={{ width: `${pct}%`, background: color }} />
        </div>
        <span className="text-xs tabular-nums text-[var(--text-secondary)]">{n.toFixed(2)}</span>
      </div>
    );
  }

  function SortIcon({ state }) {
    if (!state) return <span className="inline-block w-3 text-[var(--text-secondary)]/40">↕</span>;
    return <span className="inline-block w-3">{state === "asc" ? "↑" : "↓"}</span>;
  }

  function renderCell(column, value) {
    if (value === null || value === undefined || value === "") {
      return <span className="text-[var(--text-secondary)]">—</span>;
    }
    if (isRedactedValue(value)) return <MaskedCell value={value} />;
    if (isMaskedValue(value)) return <MaskedCell value={value} />;
    if (isStatusWord(value)) return <StatusBadge value={value} />;
    if (isFraudScoreColumn(column)) return <FraudBar value={value} />;
    if (isCurrencyColumn(column) && typeof value === "number") {
      return <span className="tabular-nums">{formatINR(value)}</span>;
    }
    if (typeof value === "number") {
      return <span className="tabular-nums">{value.toLocaleString()}</span>;
    }
    return String(value);
  }

  function toCSVCell(column, value) {
    if (isRedactedValue(value) || isMaskedValue(value)) return "PROTECTED";
    if (value === null || value === undefined) return "";
    const str = String(value);
    return /[",\n]/.test(str) ? `"${str.replace(/"/g, '""')}"` : str;
  }

  function downloadCSV(columns, rows, filename) {
    const header = columns.map((c) => toCSVCell(c, c)).join(",");
    const body = rows.map((row) => columns.map((c) => toCSVCell(c, row[c])).join(",")).join("\n");
    const blob = new Blob([header + "\n" + body], { type: "text/csv;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  }

  window.Sentinel.TableRenderer = function TableRenderer({ columns, rows, title }) {
    const [filter, setFilter] = React.useState("");
    const [sortColumn, setSortColumn] = React.useState(null);
    const [sortDir, setSortDir] = React.useState(null); // "asc" | "desc" | null
    const [page, setPage] = React.useState(1);

    const safeRows = rows || [];
    const safeColumns = columns || [];

    const filtered = React.useMemo(() => {
      if (!filter.trim()) return safeRows;
      const needle = filter.trim().toLowerCase();
      return safeRows.filter((row) => safeColumns.some((c) => String(row[c] ?? "").toLowerCase().includes(needle)));
    }, [safeRows, safeColumns, filter]);

    const sorted = React.useMemo(() => {
      if (!sortColumn || !sortDir) return filtered;
      const copy = filtered.slice();
      copy.sort((a, b) => (sortDir === "asc" ? compareValues(a[sortColumn], b[sortColumn]) : compareValues(b[sortColumn], a[sortColumn])));
      return copy;
    }, [filtered, sortColumn, sortDir]);

    const totalPages = Math.max(1, Math.ceil(sorted.length / ROWS_PER_PAGE));
    const clampedPage = Math.min(page, totalPages);
    const pageRows = sorted.slice((clampedPage - 1) * ROWS_PER_PAGE, clampedPage * ROWS_PER_PAGE);

    const handleSort = (col) => {
      setPage(1);
      if (sortColumn !== col) {
        setSortColumn(col);
        setSortDir("asc");
      } else if (sortDir === "asc") {
        setSortDir("desc");
      } else {
        setSortColumn(null);
        setSortDir(null);
      }
    };

    return (
      <div className="my-2">
        <div className="flex items-center justify-between gap-2 mb-2">
          {title ? <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--text-secondary)]">{title}</h4> : <span />}
          <div className="flex items-center gap-2">
            <input
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setPage(1);
              }}
              placeholder="Filter..."
              className="text-xs px-2 py-1 rounded-lg bg-[var(--input-bg)] border border-[var(--border)] outline-none focus:ring-1 focus:ring-blue-600"
            />
            <button
              onClick={() => downloadCSV(safeColumns, sorted, `${(title || "table").toLowerCase().replace(/\s+/g, "-")}.csv`)}
              className="text-xs px-2 py-1 rounded-lg border border-[var(--border)] hover:bg-black/5 dark:hover:bg-white/5"
              title="Download CSV"
            >
              ⭳ CSV
            </button>
          </div>
        </div>

        <div className="overflow-x-auto rounded-xl border border-[var(--border)]">
          <table className="min-w-full text-[13px] border-collapse">
            <thead className="sticky top-0 bg-[var(--sidebar-bg)] z-[1]">
              <tr>
                {safeColumns.map((col) => (
                  <th
                    key={col}
                    onClick={() => handleSort(col)}
                    className="text-left font-medium border-b border-[var(--border)] px-3 py-2 whitespace-nowrap cursor-pointer select-none hover:bg-black/5 dark:hover:bg-white/5"
                  >
                    <span className="inline-flex items-center gap-1">
                      {col}
                      <SortIcon state={sortColumn === col ? sortDir : null} />
                    </span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {pageRows.map((row, idx) => (
                <tr key={idx} className={idx % 2 === 1 ? "bg-black/[0.02] dark:bg-white/[0.02]" : ""}>
                  {safeColumns.map((col) => (
                    <td
                      key={col}
                      className={`px-3 py-2 border-b border-[var(--border)]/60 whitespace-nowrap ${
                        isCurrencyColumn(col) || typeof row[col] === "number" ? "text-right" : ""
                      }`}
                    >
                      {renderCell(col, row[col])}
                    </td>
                  ))}
                </tr>
              ))}
              {pageRows.length === 0 && (
                <tr>
                  <td colSpan={safeColumns.length} className="px-3 py-4 text-center text-[var(--text-secondary)]">
                    No rows match
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>

        <div className="flex items-center justify-between mt-1.5 text-xs text-[var(--text-secondary)]">
          <span>
            {sorted.length} of {safeRows.length} rows
          </span>
          {sorted.length > ROWS_PER_PAGE && (
            <div className="flex items-center gap-1">
              <button
                disabled={clampedPage <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
                className="px-2 py-1 rounded border border-[var(--border)] disabled:opacity-40"
              >
                Prev
              </button>
              {Array.from({ length: totalPages }, (_, i) => i + 1).map((p) => (
                <button
                  key={p}
                  onClick={() => setPage(p)}
                  className={`px-2 py-1 rounded border ${
                    p === clampedPage ? "border-blue-500 bg-blue-600/20" : "border-[var(--border)]"
                  }`}
                >
                  {p}
                </button>
              ))}
              <button
                disabled={clampedPage >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                className="px-2 py-1 rounded border border-[var(--border)] disabled:opacity-40"
              >
                Next
              </button>
            </div>
          )}
        </div>
      </div>
    );
  };
})();
