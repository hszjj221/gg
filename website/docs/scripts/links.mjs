import { statSync } from "node:fs";
import { pages } from "../pages.mjs";

const GITHUB = "https://github.com/hszjj221/gg/";
const repositoryRoot = new URL("../../../", import.meta.url);
const publishedRoutes = new Map(pages.map(({ src, dest }) => [
  src,
  `/${dest.replace(/(^|\/)index\.md$/, "$1").replace(/\.md$/, "")}`,
]));

export function rewriteHref(raw, source = "README.md") {
  const href = raw.trim();
  if (href === "" || /^[#/?]/.test(href) || /^[a-z][a-z0-9+.-]*:/i.test(href)) return href;

  const suffixAt = href.search(/[?#]/);
  const suffix = suffixAt === -1 ? "" : href.slice(suffixAt);
  const target = new URL(suffixAt === -1 ? href : href.slice(0, suffixAt), new URL(source, repositoryRoot));
  if (!target.pathname.startsWith(repositoryRoot.pathname)) {
    throw new Error(`${source} links outside the repository: ${href}`);
  }
  const repoPath = target.pathname.slice(repositoryRoot.pathname.length);
  const route = publishedRoutes.get(repoPath);
  const entry = statSync(target, { throwIfNoEntry: false });
  if (!entry) throw new Error(`${source} links to a missing repository path: ${href}`);
  if (route !== undefined) return route + suffix;

  return `${GITHUB}${entry.isDirectory() ? "tree" : "blob"}/main/${repoPath}${suffix}`;
}

// Match code spans before links so literal examples bypass link validation.
const inlineMarkdown = /(?<!`)(`+)(?!`).*?(?<!`)\1(?!`)|(!?\[[^\]]*\])\(([^)\s]+)(\s+"[^"]*")?\)/g;

export function rewriteMarkdown(text, source) {
  const lines = text.split("\n");
  const out = [];
  let fence = null;
  for (let i = 0; i < lines.length; i += 1) {
    let line = lines[i];
    const boundary = line.match(/^\s*(`{3,}|~{3,})(.*)$/);
    if (fence) {
      if (boundary?.[1].startsWith(fence) && boundary[2].trim() === "") fence = null;
      out.push(line);
      continue;
    }
    if (boundary) {
      fence = boundary[1];
      out.push(line);
      continue;
    }

    // Keep the explicit IDs used in published guides as VitePress heading IDs.
    const anchor = line.match(/^<a id="([A-Za-z0-9_-]+)"><\/a>\s*$/);
    if (anchor) {
      let next = i + 1;
      while (next < lines.length && lines[next].trim() === "") next += 1;
      if (!/^#{1,6} .+/.test(lines[next] ?? "") || lines[next].includes("{#")) {
        throw new Error(`${source} has an anchor without a matching heading: ${anchor[1]}`);
      }
      line = `${lines[next]} {#${anchor[1]}}`;
      i = next;
    }

    out.push(line.replace(inlineMarkdown, (full, ticks, label, href, title = "") => {
      return ticks ? full : `${label}(${rewriteHref(href, source)}${title})`;
    }));
  }
  return out.join("\n");
}
