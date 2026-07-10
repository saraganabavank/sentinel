window.Sentinel = window.Sentinel || {};

function isPlainObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}

// Renders bare JSON a tool/LLM response echoed unfenced into the answer
// text (see utils/parseMessage.js). An array of objects becomes a table via
// TableRenderer -- unioning keys across rows, since real tool output is
// often inconsistent about field naming/casing row to row. Anything else
// (a single object, an array of primitives) is pretty-printed through
// CodeBlock so it at least gets consistent styling, highlighting, and a
// copy button instead of one unbroken line.
window.Sentinel.JsonBlock = function JsonBlock({ data }) {
  const isTable = Array.isArray(data) && data.length > 0 && data.every(isPlainObject);

  if (isTable) {
    const columns = [];
    const seen = new Set();
    data.forEach((row) => {
      Object.keys(row).forEach((k) => {
        if (!seen.has(k)) {
          seen.add(k);
          columns.push(k);
        }
      });
    });
    return <window.Sentinel.TableRenderer columns={columns} rows={data} />;
  }

  return <window.Sentinel.CodeBlock lang="json" code={JSON.stringify(data, null, 2)} />;
};
