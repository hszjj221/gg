import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { shouldResync, watchSources } from "./watch-sources.mjs";

test("only published sources schedule a resync", () => {
  assert.equal(shouldResync("root", "README.md"), true);
  assert.equal(shouldResync("root", "README.zh-CN.md"), true);
  assert.equal(shouldResync("root", "CONTRIBUTING.md"), false);
  assert.equal(shouldResync("root", null), false);
  assert.equal(shouldResync("docs", "usage.md"), true);
  assert.equal(shouldResync("docs", "usage.zh-CN.md"), true);
  assert.equal(shouldResync("docs", "demo.tape"), false);
  assert.equal(shouldResync("docs", "core-plugin.md"), false);
});

function delay(ms) {
  return new Promise((resolve) => {
    setTimeout(resolve, ms);
  });
}

for (const source of ["README.md", "docs/usage.md"]) {
  test("editing " + source + " notifies the watcher", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "gg-docs-watch-"));
    const docsDir = path.join(root, "docs");
    fs.mkdirSync(docsDir);
    const file = path.join(root, source);
    fs.writeFileSync(file, "# Guide\n");
    let notified = false;
    const stop = watchSources(() => { notified = true; }, { root, docsDir });
    try {
      // Directory watchers can miss the first event while the OS starts
      // watching. Repeat the same kind of edit until an event arrives.
      const deadline = Date.now() + 2000;
      while (!notified && Date.now() < deadline) {
        fs.appendFileSync(file, "edit\n");
        await delay(30);
      }
      assert.ok(notified, "no resync was scheduled for " + source);
    } finally {
      stop();
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
}
