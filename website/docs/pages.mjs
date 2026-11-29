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
  ...docs.flatMap((doc) => [
    { src: `docs/${doc.name}.zh-CN.md`, dest: `${doc.name}.md` },
    { src: `docs/${doc.name}.md`, dest: `en/${doc.name}.md` },
  ]),
];
