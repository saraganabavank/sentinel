window.Sentinel = window.Sentinel || {};

(function () {
  // KaTeX's renderToString HTML-escapes every text node it emits and only
  // ever produces its own fixed markup structure (span/mfrac/mrow/...) --
  // unlike arbitrary LLM prose it can't be used to inject a <script> or
  // event handler, so dangerouslySetInnerHTML is the standard, safe way to
  // mount its output. This -- along with CodeBlock.jsx's use of
  // highlight.js output -- is a deliberate, narrow exception to
  // utils/markdown.js's "never dangerouslySetInnerHTML on LLM content" rule.
  function renderKatex(tex, displayMode) {
    if (!window.katex) return null;
    try {
      return window.katex.renderToString(tex, { throwOnError: false, displayMode });
    } catch (err) {
      return null;
    }
  }

  window.Sentinel.renderInlineMath = function renderInlineMath(tex, key) {
    const html = renderKatex(tex, false);
    if (!html) return React.createElement("code", { key }, `\\(${tex}\\)`);
    return React.createElement("span", { key, dangerouslySetInnerHTML: { __html: html } });
  };

  window.Sentinel.MathBlock = function MathBlock({ tex }) {
    const html = renderKatex(tex, true);
    if (!html) {
      return React.createElement("pre", { className: "my-2 text-sm text-[var(--text-secondary)] whitespace-pre-wrap" }, tex);
    }
    return React.createElement("div", { className: "my-2 overflow-x-auto", dangerouslySetInnerHTML: { __html: html } });
  };
})();
