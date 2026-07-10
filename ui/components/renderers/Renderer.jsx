window.Sentinel = window.Sentinel || {};

// The final stage of the pipeline: raw LLM text -> parseMessage
// (utils/parseMessage.js) -> Renderer. Each parsed block is dispatched to
// its sub-component purely by `block.type`. Adding a new block type means
// adding one entry to BLOCK_RENDERERS and one case in parseMessage.js --
// nothing here or in any existing sub-component needs to change.
const BLOCK_RENDERERS = {
  markdown: (block, key) => <window.Sentinel.MarkdownBlock key={key} content={block.content} blockKey={key} />,
  code: (block, key) => <window.Sentinel.CodeBlock key={key} lang={block.lang} code={block.code} error={block.error} />,
  chart: (block, key) => <window.Sentinel.ChartBlock key={key} spec={block.spec} />,
  card: (block, key) => <window.Sentinel.CardBlock key={key} spec={block.spec} />,
  math: (block, key) => <window.Sentinel.MathBlock key={key} tex={block.tex} />,
  json: (block, key) => <window.Sentinel.JsonBlock key={key} data={block.data} />,
};

window.Sentinel.Renderer = {
  render(text, keyPrefix = "msg") {
    if (!text) return null;
    const blocks = window.Sentinel.parseMessage(text);
    return blocks.map((block, idx) => {
      const key = `${keyPrefix}-${idx}`;
      const renderBlock = BLOCK_RENDERERS[block.type];
      return renderBlock ? renderBlock(block, key) : null;
    });
  },
};
