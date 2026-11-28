import fs from "node:fs";
import path from "node:path";

import { pages } from "../pages.mjs";

const sources = new Set(pages.map(({ src }) => src));

export function shouldResync(kind, filename) {
  if (!filename) return false;
  const base = path.basename(String(filename));
  if (kind === "root") return sources.has(base);
  if (kind === "docs") return sources.has("docs/" + base);
  return false;
}

// Watch the published README and guide sources. VitePress only sees the
// generated copies under website/docs/src, so this is what keeps `npm run dev` current.
export function watchSources(onChange, dirs) {
  const notify = (kind) => (_event, filename) => {
    if (shouldResync(kind, filename)) onChange();
  };
  const watchers = [
    fs.watch(dirs.root, notify("root")),
    fs.watch(dirs.docsDir, notify("docs")),
  ];
  return () => {
    for (const watcher of watchers) watcher.close();
  };
}
