import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { shouldResync, watchSources } from "./watch-sources.mjs";

test("only the README files and docs markdown schedule a resync", () => {
  assert.equal(shouldResync("root", "README.md"), true);
  assert.equal(shouldResync("root", "README.zh-CN.md"), true);
  assert.equal(shouldResync("root", "CONTRIBUTING.md"), false);
  assert.equal(shouldResync("root", null), false);
  assert.equal(shouldResync("docs", "usage.md"), true);
  assert.equal(shouldResync("docs", "usage.zh-CN.md"), true);
  assert.equal(shouldResync("docs", "demo.tape"), false);
});

function delay(ms) {
  return new Promise((resolve) => {
    setTimeout(resolve, ms);
  });
}

test("a README or docs edit notifies the watcher", async () => {
  for (const relativePath of ["README.md", "docs/usage.md"]) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "gg-docs-watch-"));
    const docsDir = path.join(root, "docs");
    fs.mkdirSync(docsDir);
    const target = path.join(root, relativePath);
    fs.writeFileSync(target, "# original\n");

    let notified = false;
    const stop = watchSources(() => {
      notified = true;
    }, { root, docsDir });
    try {
      // Filesystem event delivery may start asynchronously on macOS.
      // Keep changing the target until the live watcher sees a change.
      for (let revision = 1; revision <= 20 && !notified; revision += 1) {
        fs.writeFileSync(target, `# revision ${revision}\n`);
        await delay(100);
      }
      assert.ok(notified, `watcher did not see an edit to ${relativePath}`);
    } finally {
      stop();
      fs.rmSync(root, { recursive: true, force: true });
    }
  }
});
