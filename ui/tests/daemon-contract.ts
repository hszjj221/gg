import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, rm } from 'node:fs/promises';
import { createServer as createHTTPServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import type { Readable } from 'node:stream';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { createServer } from 'vite';
import type { RunEvent } from '../src/types';

const uiRoot = fileURLToPath(new URL('../', import.meta.url));

async function daemonEndpoint(stderr: Readable) {
  const lines = createInterface({ input: stderr });
  const startupLog = [];
  for await (const line of lines) {
    startupLog.push(line);
    let record;
    try {
      record = JSON.parse(line);
    } catch {
      continue;
    }
    if (record.msg === 'http listening') return `http://${record.addr}`;
  }
  throw new Error(`ggd did not announce its loopback endpoint:\n${startupLog.join('\n')}`);
}

test('The shared Web and Electron client matches the daemon RPC and SSE contract', {
  timeout: 20_000,
  skip: process.platform === 'win32' && 'daemon instance locking requires flock',
}, async (t) => {
  const workspace = await mkdtemp(join(tmpdir(), 'gg-ui-contract-'));
  const stop: { daemon?: () => Promise<void>; upstream?: () => Promise<void>; vite?: () => Promise<void> } = {};
  t.after(async () => {
    try {
      await stop.daemon?.();
    } finally {
      try {
        await Promise.all([stop.upstream?.(), stop.vite?.()]);
      } finally {
        await rm(workspace, { recursive: true, force: true });
      }
    }
  });
  const vite = await createServer({
    root: uiRoot, configFile: false, server: { middlewareMode: true, hmr: false, watch: null },
    appType: 'custom', logLevel: 'silent',
  });
  stop.vite = () => vite.close();
  const upstream = createHTTPServer((request, response) => {
    request.resume();
    if (request.method !== 'POST' || request.url !== '/v1/chat/completions') {
      response.writeHead(404).end();
      return;
    }
    response.writeHead(200, { 'Content-Type': 'text/event-stream' });
    response.end('data: {"choices":[{"delta":{"content":"Contract reply"},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n');
  });
  stop.upstream = async () => {
    if (upstream.listening) await new Promise<void>((resolve) => upstream.close(() => resolve()));
  };
  await once(upstream.listen(0, '127.0.0.1'), 'listening');
  const address = upstream.address();
  assert.ok(address && typeof address === 'object');
  const upstreamURL = `http://127.0.0.1:${address.port}/v1`;
  const token = 'gg-ui-contract';
  const daemon = spawn(join(uiRoot, 'bin', 'ggd'), [
    '--http', '127.0.0.1:0', '--token', token, '--exit-on-stdin-eof',
    '--cwd', workspace, '--api-key', 'offline-test', '--base-url', upstreamURL,
    '--no-scheduler', '--no-memory', '--no-skills', '--no-context-files',
  ], {
    // With no inherited environment, ggd resolves its local state in this
    // workspace. The fixture cannot read user config or start live channels.
    cwd: workspace, env: { GG_LOG_LEVEL: 'info' }, stdio: ['pipe', 'ignore', 'pipe'], timeout: 15_000, killSignal: 'SIGKILL',
  });
  const exited = once(daemon, 'exit').catch((error) => [null, error.message]);
  stop.daemon = async () => {
    daemon.stdin.end();
    const [code, signal] = await exited;
    assert.equal(code, 0, `ggd exit: ${signal ?? code}`);
  };

  const endpoint = await daemonEndpoint(daemon.stderr);
  const { API, HttpTransport, RPCError } = await vite.ssrLoadModule('/src/transport.ts') as typeof import('../src/transport');
  const client = new API(new HttpTransport(endpoint, token));
  const info = await client.negotiate();
  assert.match(info.protocolVersion, /^1\./);
  assert.equal(client.supports('run.reattach'), true);
  assert.equal(client.supports('artifact'), true);
  assert.deepEqual(await client.listSessions(), []);

  const session = await client.createSession('Contract session', 'personal');
  assert.ok(session.sessionId);
  assert.equal(session.sessionName, 'Contract session');
  assert.equal((await client.openSession(session.sessionId)).modelName, session.modelName);
  assert.equal((await client.renameSession(session.sessionId, 'Renamed session')).sessionName, 'Renamed session');
  assert.equal((await client.getSession(session.sessionId)).sessionName, 'Renamed session');
  const [summary] = await client.listSessions();
  assert.equal(summary.id, session.sessionId);
  assert.equal(summary.name, 'Renamed session');
  assert.equal(await client.activeRun(session.sessionId), null);
  assert.deepEqual(await client.listArtifacts(), []);

  const { runId } = await client.startRun(session.sessionId, 'Contract prompt');
  const events: RunEvent[] = [];
  const sequence = await client.watchRun(runId, 0, (event) => events.push(event), AbortSignal.timeout(5_000));
  assert.ok(events.some(({ type, agent }) => type === 'agent_event' && agent?.type === 'text_delta'));
  const terminal = events.at(-1);
  assert.ok(terminal?.result);
  assert.equal(terminal.type, 'run_completed');
  assert.equal(terminal.result.Content, 'Contract reply');
  assert.equal(terminal.result.ModelName, session.modelName);
  assert.equal(terminal.sequence, sequence);
  const replay = await client.waitRun(runId, 0);
  assert.equal(replay.done, true);
  assert.deepEqual(replay.events, events);
  assert.equal((await client.runStatus(runId)).done, true);
  assert.ok((await client.getSession(session.sessionId)).messages.some(({ role, content }) =>
    role === 'assistant' && content === 'Contract reply'));

  await assert.rejects(client.createSession('Invalid', 'unknown'), (error) =>
    error instanceof RPCError && error.numericCode === -32602);
  await assert.rejects(client.runStatus('missing'), (error) =>
    error instanceof RPCError && error.code === 'run_not_found' && error.numericCode === -32002 && !error.retryable);
});
