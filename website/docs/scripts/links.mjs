import { posix as path } from "node:path";
import { publishedRoutes } from "../pages.mjs";

const GITHUB_REPO = "https://github.com/hszjj221/gg";

// Resolve repository-relative markdown links from the source file's location.
export function rewriteHref(raw, source) {
  const href = String(raw).trim();
  if (!href || href.startsWith("#") || href.startsWith("/") || /^[a-z][a-z0-9+.-]*:/i.test(href)) {
    return href;
  }

  const suffixAt = href.search(/[?#]/);
  const target = suffixAt < 0 ? href : href.slice(0, suffixAt);
  const suffix = suffixAt < 0 ? "" : href.slice(suffixAt);
  if (!target) return href;

  const repoPath = path.join(path.dirname(source), target);
  const route = publishedRoutes.get(repoPath);
  if (route) return route + suffix;

  const kind = repoPath.endsWith("/") ? "tree" : "blob";
  return GITHUB_REPO + "/" + kind + "/main/" + repoPath + suffix;
}

// Explicit <a id> anchors are how the usage guide and the Chinese architecture
// page keep stable hashes. VitePress rejects other raw tags, so fold each
// anchor onto the heading it introduces.
export function hoistHtmlAnchors(text) {
  const lines = text.split("\n");
  let fence = null;
  const out = [];
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    const open = line.match(/^(\s*)(`{3,}|~{3,})/);
    if (open) {
      const marker = open[2][0];
      fence = !fence ? marker : fence === marker ? null : fence;
      out.push(line);
      continue;
    }
    if (!fence) {
      const anchor = line.match(/^<a id="([A-Za-z0-9_-]+)"><\/a>\s*$/);
      if (anchor) {
        let next = i + 1;
        while (next < lines.length && lines[next].trim() === "") next += 1;
        const heading = lines[next] && lines[next].match(/^(#{1,6} .+)$/);
        if (heading && !heading[1].includes("{#")) {
          out.push(`${heading[1]} {#${anchor[1]}}`);
          i = next;
          continue;
        }
      }
    }
    out.push(line);
  }
  return out.join("\n");
}

export function rewriteMarkdown(text, source) {
  const lines = text.split("\n");
  let fence = null;
  const rewritten = lines
    .map((line) => {
      const open = line.match(/^(\s*)(`{3,}|~{3,})/);
      if (open) {
        const marker = open[2][0];
        if (!fence) fence = marker;
        else if (fence === marker) fence = null;
        return line;
      }
      if (fence) return line;
      return line.replace(/(!?\[[^\]]*\])\(([^)\s]+)(\s+"[^"]*")?\)/g, (full, label, href, title = "") => {
        const next = rewriteHref(href, source);
        return `${label}(${next}${title || ""})`;
      });
    })
    .join("\n");
  return hoistHtmlAnchors(rewritten);
}
