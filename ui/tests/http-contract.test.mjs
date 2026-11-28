import assert from 'node:assert/strict';
import { execFile, spawn } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { createServer } from 'vite';

const run = promisify(execFile);
const root = fileURLToPath(new URL('../../', import.meta.url));
const token = 'ui-contract-token';

async function startServer(t) {
  const dir = await mkdtemp(join(tmpdir(), 'gg-ui-contract-'));
  let child;
  let exited;
  t.after(async () => {
    try {
      child?.stdin.destroy();
      await exited;
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });
  const binary = join(dir, process.platform === 'win32' ? 'httpapi.test.exe' : 'httpapi.test');
  await run('go', ['test', '-c', '-o', binary, './internal/transport/httpapi'], { cwd: root, timeout: 120_000 });
  child = spawn(binary, ['-test.run=^TestUIContractServer$', '-test.timeout=30s'], {
    cwd: dir,
    env: { ...process.env, GG_TEST_UI_CONTRACT: '1', TMPDIR: dir, TMP: dir, TEMP: dir },
  });
  // Handle the result separately from the startup marker so a server failure
  // after startup still fails the test, with the Go test output attached.
  let output = '';
  exited = new Promise((resolve, reject) => {
    child.once('error', reject);
    child.once('close', (code) => {
      if (code === 0) resolve();
      else reject(new Error(`Go contract server exited (${code}): ${output}`));
    });
  });
  exited.catch(() => {});
  child.stderr.on('data', (chunk) => { output += chunk; });

  return Promise.race([
    new Promise((resolve) => {
      child.stdout.on('data', (chunk) => {
        output += chunk;
        const match = /^gg-contract: (http:\/\/127\.0\.0\.1:\d+)\r?$/m.exec(output);
        if (match) resolve(match[1]);
      });
    }),
    exited.then(() => { throw new Error(`Go contract server exited before reporting its address: ${output}`); }),
  ]);
}

async function waitForApproval(api, runId) {
  let after = 0;
  for (;;) {
    const { events, done } = await api.waitRun(runId, after);
    const requested = events.find((event) => event.type === 'approval_requested');
    if (requested) return requested;
    assert.equal(done, false, 'run finished before requesting approval');
    after = events.at(-1).sequence;
  }
}

function expectRPCError(RPCError, code, retryable, numericCode) {
  return (error) => {
    assert.ok(error instanceof RPCError);
    assert.equal(error.code, code);
    assert.equal(error.retryable, retryable);
    assert.equal(error.numericCode, numericCode);
    assert.ok(error.message);
    return true;
  };
}

test('the TypeScript client speaks the Go HTTP RPC and SSE contract', { timeout: 160_000 }, async (t) => {
  const vite = await createServer({
    root: fileURLToPath(new URL('../', import.meta.url)),
    configFile: false,
    server: { middlewareMode: true, hmr: false, watch: null },
    appType: 'custom',
    logLevel: 'silent',
  });
  t.after(() => vite.close());
  const { API, HttpTransport, protocolVersion, RPCError } = await vite.ssrLoadModule('/src/transport.ts');
  const endpoint = await startServer(t);
  const api = new API(new HttpTransport(endpoint, token));
  const streamSignal = () => AbortSignal.any([t.signal, AbortSignal.timeout(10_000)]);
  const info = await api.systemInfo();
  assert.equal(info.protocolVersion, protocolVersion);
  api.setCapabilities(info.capabilities);
  assert.equal(api.supports('run.approval'), true);
  assert.equal(api.supports('run.event-replay'), true);
  assert.equal(api.supports('run.reattach'), true);

  const { sessionId, sessionName } = await api.createSession('contract');
  assert.equal(sessionName, 'contract');
  assert.equal(await api.activeRun(sessionId), null);
  const { runId } = await api.startRun(sessionId, 'write a fixture');
  const requested = await waitForApproval(api, runId);
  assert.equal(requested.sessionId, sessionId);
  assert.equal(requested.runId, runId);
  assert.equal(requested.approval.request.toolName, 'write');
  assert.match(requested.approval.request.summary, /contract\.txt/);

  const active = await api.activeRun(sessionId);
  assert.equal(active.id, runId);
  assert.equal(active.done, false);
  assert.deepEqual(active.pendingApprovals, [requested.approval]);
  await assert.rejects(api.startRun(sessionId, 'second run'), expectRPCError(RPCError, 'run_conflict', true, -32003));

  const replay = [];
  let observed;
  const firstReplay = new Promise((resolve) => { observed = resolve; });
  const watching = api.watchRun(runId, requested.sequence - 1, (event) => {
    replay.push(event);
    observed(event);
  }, streamSignal());
  const [cursor, approval] = await Promise.all([
    watching,
    firstReplay.then((event) => {
      assert.deepEqual(event, requested);
      return api.approve(runId, requested.approval.id, true);
    }),
  ]);
  assert.equal(approval.ok, true);
  for (let index = 1; index < replay.length; index++) {
    assert.equal(replay[index].sequence, replay[index - 1].sequence + 1);
  }
  assert.equal(replay.find((event) => event.type === 'approval_resolved')?.approval?.id, requested.approval.id);
  assert.ok(replay.some((event) => event.agent?.type === 'text_delta' && event.agent.text === 'ok'));
  const terminal = replay.at(-1);
  assert.equal(terminal.type, 'run_completed');
  // Result predates the lower-camel-case event envelope.
  assert.equal(terminal.result.Content, 'ok');
  assert.equal(terminal.result.ModelName, 'test:model');
  assert.equal(cursor, terminal.sequence);
  const completedReplay = [];
  assert.equal(
    await api.watchRun(runId, requested.sequence, (event) => completedReplay.push(event), streamSignal()),
    cursor,
  );
  assert.deepEqual(completedReplay, replay.slice(1));
  assert.equal((await api.getSession(sessionId)).messages.at(-1).content, 'ok');

  const status = await api.runStatus(runId);
  assert.equal(status.done, true);
  assert.equal(status.lastSequence, cursor);
  assert.deepEqual(status.pendingApprovals, []);
  assert.deepEqual(await api.transport.call('run.wait', { runId, afterSequence: cursor }), { events: null, done: true });
  assert.deepEqual(await api.waitRun(runId, cursor), { events: [], done: true });
  assert.equal(await api.watchRun(runId, cursor, () => assert.fail('unexpected event after terminal'), streamSignal()), cursor);

  const canceled = await api.startRun(sessionId, 'cancel this run');
  const pending = await waitForApproval(api, canceled.runId);
  assert.equal((await api.cancelRun(canceled.runId)).ok, true);
  const canceledEvents = [];
  await api.watchRun(canceled.runId, pending.sequence, (event) => canceledEvents.push(event), streamSignal());
  assert.equal(canceledEvents.at(-1).type, 'run_canceled');

  const expired = await api.startRun(sessionId, 'expire replay');
  const failedEvents = [];
  // The provider sends 16 deltas before failing. Resume near the end so the
  // terminal event stays visible even though the first frames are evicted.
  await api.watchRun(expired.runId, 16, (event) => failedEvents.push(event), streamSignal());
  assert.equal(failedEvents.at(-1).type, 'run_failed');
  assert.match(failedEvents.at(-1).error, /fixture provider failure/);
  const historyExpired = expectRPCError(RPCError, 'event_history_expired', true, -32005);
  await assert.rejects(api.waitRun(expired.runId, 0), historyExpired);
  await assert.rejects(
    api.watchRun(expired.runId, 0, () => assert.fail('unexpected event for expired cursor'), streamSignal()),
    historyExpired,
  );

  await assert.rejects(api.runStatus('missing'), expectRPCError(RPCError, 'run_not_found', false, -32002));
  await assert.rejects(
    api.watchRun('missing', 0, () => assert.fail('unexpected event for missing run'), streamSignal()),
    expectRPCError(RPCError, 'run_not_found', false, -32002),
  );
});
