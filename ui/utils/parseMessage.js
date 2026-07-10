// parseMessage is the first stage of the render pipeline: raw LLM text ->
// parseMessage -> Renderer (components/renderers/Renderer.jsx). It walks the
// text once and pulls out the constructs that need a dedicated component —
// fenced code (including the chart-json/card-json variants), \[ \] block
// math, and bare (unfenced) JSON that some tool/LLM responses echo verbatim
// — leaving everything else as ordered "markdown" chunks that
// utils/markdown.js's block-level parser (headings/lists/tables/quotes/
// paragraphs) handles on its own pass.
window.Sentinel = window.Sentinel || {};

window.Sentinel.parseMessage = function parseMessage(text) {
  const lines = String(text || "").split("\n");
  const blocks = [];
  let mdBuffer = [];
  let i = 0;

  function flushMarkdown() {
    if (mdBuffer.length === 0) return;
    const content = mdBuffer.join("\n");
    const trimmed = content.trim();
    mdBuffer = [];
    if (trimmed === "") return;

    // A markdown chunk whose *entire* trimmed content parses as a JSON
    // array/object (not just a snippet inside prose) is almost always a
    // tool result the LLM echoed back unfenced, e.g. "[{\"id\":...}, ...]"
    // — render it structured instead of as one unreadable wall of text.
    if (/^[[{]/.test(trimmed)) {
      try {
        const data = JSON.parse(trimmed);
        blocks.push({ type: "json", data });
        return;
      } catch (err) {
        // Not actually JSON — fall through and render as markdown/prose.
      }
    }
    blocks.push({ type: "markdown", content });
  }

  while (i < lines.length) {
    const trimmed = lines[i].trim();

    // Fenced block: ``` / ```lang / ```chart-json / ```card-json
    if (trimmed.startsWith("```")) {
      flushMarkdown();
      const lang = trimmed.slice(3).trim().toLowerCase();
      const codeLines = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++; // skip closing fence
      const raw = codeLines.join("\n");

      if (lang === "chart-json" || lang === "card-json") {
        try {
          const spec = JSON.parse(raw);
          blocks.push({ type: lang === "chart-json" ? "chart" : "card", spec });
        } catch (err) {
          blocks.push({ type: "code", lang: "json", code: raw, error: `Invalid ${lang}: ${err.message}` });
        }
      } else {
        blocks.push({ type: "code", lang, code: raw });
      }
      continue;
    }

    // Block math: a line containing only "\[" up to a line containing only "\]"
    if (trimmed === "\\[") {
      flushMarkdown();
      const texLines = [];
      i++;
      while (i < lines.length && lines[i].trim() !== "\\]") {
        texLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++; // skip closing \]
      blocks.push({ type: "math", tex: texLines.join("\n").trim() });
      continue;
    }

    mdBuffer.push(lines[i]);
    i++;
  }

  flushMarkdown();
  return blocks;
};
