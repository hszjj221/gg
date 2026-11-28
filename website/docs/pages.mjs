// Doc stems that exist as docs/<name>.md and docs/<name>.zh-CN.md.
export const docs = [
  { name: "usage", zh: "使用说明", en: "Usage" },
  { name: "architecture", zh: "架构", en: "Architecture" },
  { name: "rag", zh: "知识库", en: "Knowledge base" },
  { name: "connectors", zh: "连接器", en: "Connectors" },
  { name: "browser", zh: "浏览器", en: "Browser" },
  { name: "media", zh: "媒体", en: "Media" },
  { name: "telegram", zh: "Telegram", en: "Telegram" },
  { name: "diagnostics", zh: "诊断", en: "Diagnostics" },
];

export const pages = [
  { src: "README.zh-CN.md", dest: "index.md" },
  { src: "README.md", dest: "en/index.md" },
  ...docs.flatMap(({ name }) => [
    { src: "docs/" + name + ".zh-CN.md", dest: name + ".md" },
    { src: "docs/" + name + ".md", dest: "en/" + name + ".md" },
  ]),
];

export const publishedRoutes = new Map(
  pages.map(({ src, dest }) => [src, "/" + dest.replace(/(^|\/)index\.md$/, "$1").replace(/\.md$/, "")]),
);
