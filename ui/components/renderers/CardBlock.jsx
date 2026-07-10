window.Sentinel = window.Sentinel || {};

// Renders a ```card-json fenced block: { title, subtitle, image|favicon,
// url, linkText }.
window.Sentinel.CardBlock = function CardBlock({ spec }) {
  if (!spec || !spec.title) {
    return <div className="my-2 text-xs text-red-400">Invalid card-json block.</div>;
  }
  const icon = spec.image || spec.favicon;

  return (
    <div className="my-2 flex items-start gap-3 rounded-xl border border-[var(--border)] p-3 max-w-md bg-black/10">
      {icon && (
        <img
          src={icon}
          alt=""
          className="w-10 h-10 rounded-md object-cover shrink-0"
          onError={(e) => {
            e.currentTarget.style.display = "none";
          }}
        />
      )}
      <div className="min-w-0 flex-1">
        <div className="font-medium truncate">{spec.title}</div>
        {spec.subtitle && <div className="text-sm text-[var(--text-secondary)] truncate">{spec.subtitle}</div>}
        {spec.url && (
          <a
            href={spec.url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-block mt-2 text-xs font-medium px-2.5 py-1 rounded-lg bg-blue-600/20 text-blue-400 hover:bg-blue-600/30 transition-colors"
          >
            {spec.linkText || "Open link"}
          </a>
        )}
      </div>
    </div>
  );
};
