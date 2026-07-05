// A small, hand-rolled markdown renderer that outputs React elements
// directly (never dangerouslySetInnerHTML / raw HTML strings) — since this
// renders LLM-generated text, going through React's own text-node escaping
// is what keeps a crafted response from ever executing as HTML/script.
// Supports: **bold**, `inline code`, fenced ``` code blocks, bullet lists,
// numbered lists, simple "| a | b |" tables, and paragraphs. Anything else
// falls back to a plain paragraph — good enough for the kinds of answers
// Sentinel actually produces (prose, transaction tables, short lists).
window.Sentinel = window.Sentinel || {};

window.Sentinel.markdown = {
  render(text, keyPrefix = "md") {
    if (!text) return null;
    const lines = String(text).split("\n");
    const blocks = [];
    let i = 0;
    let key = 0;

    while (i < lines.length) {
      const line = lines[i];

      if (line.trim() === "") {
        i++;
        continue;
      }

      // Fenced code block
      if (line.trim().startsWith("```")) {
        const lang = line.trim().slice(3).trim();
        const codeLines = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith("```")) {
          codeLines.push(lines[i]);
          i++;
        }
        i++; // skip closing ```
        blocks.push(
          React.createElement(
            "pre",
            { key: `${keyPrefix}-${key++}`, className: "bg-black/30 dark:bg-black/40 rounded-lg p-3 my-2 overflow-x-auto text-[13px] font-mono" },
            React.createElement("code", { className: lang ? `language-${lang}` : undefined }, codeLines.join("\n"))
          )
        );
        continue;
      }

      // Table: a run of lines starting with "|"
      if (line.trim().startsWith("|")) {
        const tableLines = [];
        while (i < lines.length && lines[i].trim().startsWith("|")) {
          tableLines.push(lines[i].trim());
          i++;
        }
        blocks.push(renderTable(tableLines, `${keyPrefix}-${key++}`));
        continue;
      }

      // Bullet list
      if (/^[-*]\s+/.test(line.trim())) {
        const items = [];
        while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
          items.push(lines[i].trim().replace(/^[-*]\s+/, ""));
          i++;
        }
        blocks.push(
          React.createElement(
            "ul",
            { key: `${keyPrefix}-${key++}`, className: "list-disc list-inside my-2 space-y-1" },
            items.map((item, idx) => React.createElement("li", { key: idx }, renderInline(item)))
          )
        );
        continue;
      }

      // Numbered list
      if (/^\d+\.\s+/.test(line.trim())) {
        const items = [];
        while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
          items.push(lines[i].trim().replace(/^\d+\.\s+/, ""));
          i++;
        }
        blocks.push(
          React.createElement(
            "ol",
            { key: `${keyPrefix}-${key++}`, className: "list-decimal list-inside my-2 space-y-1" },
            items.map((item, idx) => React.createElement("li", { key: idx }, renderInline(item)))
          )
        );
        continue;
      }

      // Paragraph: consume until the next blank line
      const paraLines = [];
      while (i < lines.length && lines[i].trim() !== "" && !lines[i].trim().startsWith("```") && !lines[i].trim().startsWith("|")) {
        paraLines.push(lines[i]);
        i++;
      }
      blocks.push(
        React.createElement("p", { key: `${keyPrefix}-${key++}`, className: "my-1 leading-relaxed" }, renderInline(paraLines.join(" ")))
      );
    }

    return blocks;
  },
};

// renderInline handles **bold** and `code` spans within a single line,
// returning an array of strings/elements safe to pass as React children.
function renderInline(text) {
  const nodes = [];
  const pattern = /(\*\*[^*]+\*\*|`[^`]+`)/g;
  let lastIndex = 0;
  let match;
  let key = 0;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith("**")) {
      nodes.push(React.createElement("strong", { key: `b${key++}` }, token.slice(2, -2)));
    } else {
      nodes.push(
        React.createElement("code", { key: `c${key++}`, className: "bg-black/20 dark:bg-white/10 rounded px-1 py-0.5 text-[13px] font-mono" }, token.slice(1, -1))
      );
    }
    lastIndex = pattern.lastIndex;
  }
  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

function renderTable(lines, keyPrefix) {
  const rows = lines
    .filter((line) => !/^\|[\s:|-]+\|$/.test(line)) // drop the "|---|---|" separator row
    .map((line) =>
      line
        .replace(/^\||\|$/g, "")
        .split("|")
        .map((cell) => cell.trim())
    );
  if (rows.length === 0) return null;
  const [header, ...body] = rows;
  return React.createElement(
    "div",
    { key: keyPrefix, className: "my-2 overflow-x-auto" },
    React.createElement(
      "table",
      { className: "min-w-full text-[13px] border-collapse" },
      React.createElement(
        "thead",
        null,
        React.createElement(
          "tr",
          null,
          header.map((cell, idx) =>
            React.createElement("th", { key: idx, className: "text-left font-medium border-b border-current/20 px-2 py-1" }, renderInline(cell))
          )
        )
      ),
      React.createElement(
        "tbody",
        null,
        body.map((row, rIdx) =>
          React.createElement(
            "tr",
            { key: rIdx },
            row.map((cell, cIdx) => React.createElement("td", { key: cIdx, className: "px-2 py-1 border-b border-current/10" }, renderInline(cell)))
          )
        )
      )
    )
  );
}
