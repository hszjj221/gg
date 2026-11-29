import assert from "node:assert/strict";
import test from "node:test";
import { rewriteHref, rewriteMarkdown } from "./links.mjs";

test("rewrites README and docs links onto the locale paths", () => {
  assert.equal(rewriteHref("README.zh-CN.md"), "/");
  assert.equal(rewriteHref("README.md"), "/en/");
  assert.equal(rewriteHref("docs/architecture.md"), "/en/architecture");
  assert.equal(rewriteHref("docs/architecture.md#security-model"), "/en/architecture#security-model");
  assert.equal(rewriteHref("docs/architecture.zh-CN.md"), "/architecture");
  assert.equal(rewriteHref("docs/architecture.zh-CN.md#安全模型"), "/architecture#安全模型");
  assert.equal(rewriteHref("diagnostics.md", "docs/architecture.md"), "/en/diagnostics");
  assert.equal(rewriteHref("diagnostics.zh-CN.md", "docs/architecture.md"), "/diagnostics");
  assert.equal(rewriteHref("./rag.md", "docs/architecture.md"), "/en/rag");
  assert.equal(
    rewriteHref("SECURITY.md"),
    "https://github.com/hszjj221/gg/blob/main/SECURITY.md",
  );
  assert.equal(rewriteHref("LICENSE"), "https://github.com/hszjj221/gg/blob/main/LICENSE");
  assert.equal(rewriteHref("https://t.me/BotFather"), "https://t.me/BotFather");
  assert.equal(rewriteHref("#security-model"), "#security-model");
  assert.equal(rewriteHref("../README.md", "docs/architecture.md"), "/en/");
  assert.equal(rewriteHref("../README.zh-CN.md", "docs/architecture.md"), "/");
  assert.equal(rewriteHref("docs/usage.md#web-and-electron"), "/en/usage#web-and-electron");
  assert.equal(rewriteHref("docs/usage.zh-CN.md#scheduler"), "/usage#scheduler");
  assert.equal(rewriteHref("usage.zh-CN.md#computer-tools", "docs/architecture.md"), "/usage#computer-tools");
  assert.equal(rewriteHref("architecture.md#mcp-servers", "docs/architecture.md"), "/en/architecture#mcp-servers");
  assert.equal(
    rewriteHref("../CONTRIBUTING.md", "docs/architecture.md"),
    "https://github.com/hszjj221/gg/blob/main/CONTRIBUTING.md",
  );
  assert.equal(
    rewriteHref("docs/demo.tape"),
    "https://github.com/hszjj221/gg/blob/main/docs/demo.tape",
  );
});

test("links to repository documents that are outside the published page list", () => {
  assert.equal(
    rewriteHref("personal-agent.md#p4-scope-and-stop-condition", "docs/architecture.md"),
    "https://github.com/hszjj221/gg/blob/main/docs/personal-agent.md#p4-scope-and-stop-condition",
  );
  assert.equal(
    rewriteHref("docs/core-plugin.zh-CN.md", "README.zh-CN.md"),
    "https://github.com/hszjj221/gg/blob/main/docs/core-plugin.zh-CN.md",
  );
  assert.throws(() => rewriteHref("core-plugin.md", "README.md"), /missing repository path/);
  assert.throws(() => rewriteHref("../core-plugin.md", "docs/architecture.md"), /missing repository path/);
});

test("folds explicit anchors onto the following heading", () => {
  const input = ["<a id=\"web-and-electron\"></a>", "", "## Web 与 Electron", ""].join("\n");
  assert.match(rewriteMarkdown(input), /^## Web 与 Electron \{#web-and-electron\}$/m);
  const fenced = ["```html", "<a id=\"keep\"></a>", "## Stay", "```", ""].join("\n");
  assert.match(rewriteMarkdown(fenced), /<a id="keep"><\/a>/);
});

test("does not rewrite links inside fenced code", () => {
  const input = ["See [arch](docs/architecture.md).", "", "```bash", "cat docs/architecture.md", "```", ""].join("\n");
  const out = rewriteMarkdown(input);
  assert.match(out, /\]\(\/en\/architecture\)/);
  assert.match(out, /cat docs\/architecture\.md/);
});

test("rewrites a prose link and leaves the badge URL", () => {
  const input = "[![CI](https://example.test/badge.svg)](https://example.test) and [guide](docs/rag.md).";
  const out = rewriteMarkdown(input);
  assert.match(out, /https:\/\/example\.test\/badge\.svg/);
  assert.match(out, /\]\(\/en\/rag\)/);
});

test("rejects missing repository paths even when the published filename exists", () => {
  assert.throws(() => rewriteHref("../usage.md", "docs/architecture.md"), /docs\/architecture\.md.*\.\.\/usage\.md/);
  assert.throws(() => rewriteHref("README.md", "docs/architecture.md"), /docs\/architecture\.md.*README\.md/);
});

test("keeps nested repository links and fenced examples intact in published docs", () => {
  const input = [
    "[Governance](architecture-governance/README.md#进度)",
    "",
    "````markdown",
    "```",
    "[Example](../docs/usage.zh-CN.md)",
    "<a id=\"example\"></a>",
    "````",
    "For example, `[Usage](../usage.md)`. [Usage](usage.md)",
  ].join("\n");
  const body = rewriteMarkdown(input, "docs/architecture.md");
  assert.ok(body.includes("https://github.com/hszjj221/gg/blob/main/docs/architecture-governance/README.md#进度"));
  assert.ok(body.includes("[Example](../docs/usage.zh-CN.md)"));
  assert.ok(body.includes('<a id="example"></a>'));
  assert.ok(body.endsWith("For example, `[Usage](../usage.md)`. [Usage](/en/usage)"));
});
