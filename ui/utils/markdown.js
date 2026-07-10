// The block-level markdown renderer used by components/renderers/
// MarkdownBlock.jsx. Operates on "markdown" chunks already separated from
// fenced code / chart-json / card-json / math blocks by
// utils/parseMessage.js -- this file only ever sees headings, blockquotes,
// lists, tables, and paragraphs.
//
// Outputs React elements directly (never dangerouslySetInnerHTML / raw HTML
// strings) -- since this renders LLM-generated text, going through React's
// own text-node escaping is what keeps a crafted response from ever
// executing as HTML/script. (components/renderers/MathBlock.jsx and
// CodeBlock.jsx are the deliberate, narrow exceptions to this, each with
// their own safety argument.)
window.Sentinel = window.Sentinel || {};

window.Sentinel.markdown = {
  render(text, keyPrefix = "md") {
    if (!text) return null;
    const lines = String(text).split("\n");
    const blocks = [];
    let i = 0;
    let key = 0;

    const HEADING_CLASS = {
      1: "text-2xl font-semibold my-3",
      2: "text-xl font-semibold my-2.5",
      3: "text-lg font-semibold my-2",
      4: "text-base font-semibold my-2",
      5: "text-base font-medium my-1.5",
      6: "text-sm font-medium my-1.5",
    };

    while (i < lines.length) {
      const line = lines[i];
      const trimmed = line.trim();

      if (trimmed === "") {
        i++;
        continue;
      }

      // Heading
      const headingMatch = /^(#{1,6})\s+(.*)$/.exec(trimmed);
      if (headingMatch) {
        const level = headingMatch[1].length;
        blocks.push(
          React.createElement(
            `h${level}`,
            { key: `${keyPrefix}-${key++}`, className: HEADING_CLASS[level] },
            renderInline(headingMatch[2])
          )
        );
        i++;
        continue;
      }

      // Blockquote: a run of lines starting with ">"
      if (trimmed.startsWith(">")) {
        const quoteLines = [];
        while (i < lines.length && lines[i].trim().startsWith(">")) {
          quoteLines.push(lines[i].trim().replace(/^>\s?/, ""));
          i++;
        }
        blocks.push(
          React.createElement(
            "blockquote",
            { key: `${keyPrefix}-${key++}`, className: "border-l-4 border-[var(--border)] pl-3 my-2 text-[var(--text-secondary)] italic" },
            renderInline(quoteLines.join(" "))
          )
        );
        continue;
      }

      // Table: a run of lines starting with "|"
      if (trimmed.startsWith("|")) {
        const tableLines = [];
        while (i < lines.length && lines[i].trim().startsWith("|")) {
          tableLines.push(lines[i].trim());
          i++;
        }
        blocks.push(renderTable(tableLines, `${keyPrefix}-${key++}`));
        continue;
      }

      // Bullet list
      if (/^[-*]\s+/.test(trimmed)) {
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
      if (/^\d+\.\s+/.test(trimmed)) {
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

      // Paragraph: consume until the next block-starting line
      const paraLines = [];
      while (
        i < lines.length &&
        lines[i].trim() !== "" &&
        !/^#{1,6}\s+/.test(lines[i].trim()) &&
        !lines[i].trim().startsWith(">") &&
        !lines[i].trim().startsWith("|") &&
        !/^[-*]\s+/.test(lines[i].trim()) &&
        !/^\d+\.\s+/.test(lines[i].trim())
      ) {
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

// renderInline handles **bold**, *italic*, `code`, \(inline math\), and bare
// URL autolinking within a single line, returning an array of
// strings/elements safe to pass as React children. Bold/underline-bold are
// listed before single */_ italic in the alternation so "**x**" matches as
// bold rather than two adjacent empty italics.
function renderInline(text) {
  const nodes = [];
  const pattern = /(\*\*[^*\n]+\*\*|__[^_\n]+__|`[^`\n]+`|\\\([^\n]+?\\\)|\*[^*\n]+\*|_[^_\n]+_|https?:\/\/[^\s<>"')\]]+)/g;
  let lastIndex = 0;
  let match;
  let key = 0;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith("**") || token.startsWith("__")) {
      nodes.push(React.createElement("strong", { key: `b${key++}` }, token.slice(2, -2)));
    } else if (token.startsWith("`")) {
      nodes.push(
        React.createElement(
          "code",
          { key: `c${key++}`, className: "bg-black/20 dark:bg-white/10 rounded px-1 py-0.5 text-[13px] font-mono" },
          token.slice(1, -1)
        )
      );
    } else if (token.startsWith("\\(")) {
      nodes.push(window.Sentinel.renderInlineMath(token.slice(2, -2), `m${key++}`));
    } else if (token.startsWith("*") || token.startsWith("_")) {
      nodes.push(React.createElement("em", { key: `i${key++}` }, token.slice(1, -1)));
    } else {
      nodes.push(
        React.createElement(
          "a",
          { key: `u${key++}`, href: token, target: "_blank", rel: "noopener noreferrer", className: "text-blue-400 hover:underline break-all" },
          token
        )
      );
    }
    lastIndex = pattern.lastIndex;
  }
  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

// renderTable hands markdown pipe-tables to the same TableRenderer used for
// structured_data.type === "table" sections (components/renderers/
// TableRenderer.jsx), so pipe-tables get sort/filter/badges/CSV export too.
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
  const rowObjects = body.map((row) => {
    const obj = {};
    header.forEach((col, idx) => {
      obj[col] = row[idx];
    });
    return obj;
  });
  return React.createElement(window.Sentinel.TableRenderer, { key: keyPrefix, columns: header, rows: rowObjects });
}
