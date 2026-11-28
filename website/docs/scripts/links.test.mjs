import assert from "node:assert/strict";
import test from "node:test";
import { rewriteHref, rewriteMarkdown } from "./links.mjs";

test("rewrites published links relative to their source and preserves fragments", () => {
  const root = "README.md";
  const guide = "docs/usage.zh-CN.md";
  assert.equal(rewriteHref("README.zh-CN.md", root), "/");
  assert.equal(rewriteHref("docs/architecture.md#security-model", root), "/en/architecture#security-model");
  assert.equal(rewriteHref("docs/architecture.zh-CN.md#安全模型", root), "/architecture#安全模型");
  assert.equal(rewriteHref("./rag.md", guide), "/en/rag");
  assert.equal(rewriteHref("diagnostics.zh-CN.md", guide), "/diagnostics");
  assert.equal(rewriteHref("../README.md", guide), "/en/");
  assert.equal(rewriteHref("../README.zh-CN.md", guide), "/");
  assert.equal(rewriteHref("./usage.zh-CN.md#computer-tools", guide), "/usage#computer-tools");
  assert.equal(rewriteHref("architecture.md?print=1#mcp-servers", guide), "/en/architecture?print=1#mcp-servers");
});

test("links unpublished guides and source files back to the repository", () => {
  const github = "https://github.com/hszjj221/gg";
  const root = "README.md";
  const guide = "docs/architecture.zh-CN.md";
  assert.equal(rewriteHref("SECURITY.md", root), github + "/blob/main/SECURITY.md");
  assert.equal(rewriteHref("LICENSE", root), github + "/blob/main/LICENSE");
  assert.equal(rewriteHref("../CONTRIBUTING.md", guide), github + "/blob/main/CONTRIBUTING.md");
  assert.equal(rewriteHref("docs/demo.tape", root), github + "/blob/main/docs/demo.tape");
  assert.equal(rewriteHref("docs/core-plugin.md", root), github + "/blob/main/docs/core-plugin.md");
  assert.equal(rewriteHref("personal-agent.zh-CN.md#选择-profilep3", guide), github + "/blob/main/docs/personal-agent.zh-CN.md#选择-profilep3");
  assert.equal(rewriteHref("../internal/agent/types.go", guide), github + "/blob/main/internal/agent/types.go");
  assert.equal(rewriteHref("../internal/tools/", guide), github + "/tree/main/internal/tools/");
});

test("preserves absolute URLs and in-page fragments", () => {
  const guide = "docs/architecture.md";
  for (const href of ["https://t.me/BotFather", "//example.test/file", "/usage", "#security-model"]) {
    assert.equal(rewriteHref(href, guide), href);
  }
});

test("folds explicit anchors onto the following heading", () => {
  const input = ["<a id=\"web-and-electron\"></a>", "", "## Web 与 Electron", ""].join("\n");
  assert.match(rewriteMarkdown(input, "README.md"), /^## Web 与 Electron \{#web-and-electron\}$/m);
  const fenced = ["```html", "<a id=\"keep\"></a>", "## Stay", "```", ""].join("\n");
  assert.match(rewriteMarkdown(fenced, "README.md"), /<a id="keep"><\/a>/);
});

test("does not rewrite links inside fenced code", () => {
  const input = ["See [arch](docs/architecture.md).", "", "```bash", "[arch](docs/architecture.md)", "```", ""].join("\n");
  const out = rewriteMarkdown(input, "README.md");
  assert.match(out, /\]\(\/en\/architecture\)/);
  assert.match(out, /\[arch\]\(docs\/architecture\.md\)/);
});

test("rewrites a prose link and leaves the badge URL", () => {
  const input = "[![CI](https://example.test/badge.svg)](https://example.test) and [guide](docs/rag.md).";
  const out = rewriteMarkdown(input, "README.md");
  assert.match(out, /https:\/\/example\.test\/badge\.svg/);
  assert.match(out, /\]\(\/en\/rag\)/);
});
