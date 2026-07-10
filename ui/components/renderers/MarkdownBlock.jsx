window.Sentinel = window.Sentinel || {};

// Thin wrapper around the block-level markdown parser in utils/markdown.js,
// so Renderer.jsx's dispatch table (see components/renderers/Renderer.jsx)
// can treat "markdown" the same as every other block type.
window.Sentinel.MarkdownBlock = function MarkdownBlock({ content, blockKey }) {
  return React.createElement(React.Fragment, null, window.Sentinel.markdown.render(content, blockKey));
};
