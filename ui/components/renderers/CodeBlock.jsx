window.Sentinel = window.Sentinel || {};

(function () {
  // highlight.js escapes the code text itself and only ever wraps it in its
  // own <span class="hljs-*"> markup -- same safety argument as KaTeX in
  // MathBlock.jsx, so dangerouslySetInnerHTML is safe here too.
  function highlight(code, lang) {
    if (!window.hljs) return null;
    try {
      if (lang && window.hljs.getLanguage(lang)) {
        return window.hljs.highlight(code, { language: lang }).value;
      }
      return window.hljs.highlightAuto(code).value;
    } catch (err) {
      return null;
    }
  }

  window.Sentinel.CodeBlock = function CodeBlock({ lang, code, error }) {
    const [copied, setCopied] = React.useState(false);
    const html = highlight(code, lang);

    const handleCopy = async () => {
      try {
        await navigator.clipboard.writeText(code);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      } catch (err) {
        // Clipboard permission denied/unavailable -- button just won't confirm.
      }
    };

    return (
      <div className="my-2 rounded-lg overflow-hidden border border-[var(--border)]">
        <div className="flex items-center justify-between px-3 py-1.5 bg-black/30 text-xs text-[var(--text-secondary)]">
          <span>{lang || "text"}</span>
          <button
            onClick={handleCopy}
            className="px-2 py-0.5 rounded hover:bg-white/10 text-[var(--text-secondary)] hover:text-[var(--text-primary)] transition-colors"
          >
            {copied ? "Copied!" : "Copy"}
          </button>
        </div>
        {error && <div className="px-3 py-1.5 text-xs text-red-400 bg-red-500/10">{error}</div>}
        <pre className="bg-black/30 p-3 overflow-x-auto text-[13px] font-mono m-0">
          {html ? (
            <code className={lang ? `language-${lang}` : undefined} dangerouslySetInnerHTML={{ __html: html }} />
          ) : (
            <code className={lang ? `language-${lang}` : undefined}>{code}</code>
          )}
        </pre>
      </div>
    );
  };
})();
