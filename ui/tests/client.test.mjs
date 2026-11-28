import assert from 'node:assert/strict';
import { after, afterEach, beforeEach, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { JSDOM } from 'jsdom';
import { createServer } from 'vite';
import react from '@vitejs/plugin-react';
import { act, createElement, StrictMode } from 'react';

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  url: 'http://gg.test',
  pretendToBeVisual: true,
});
for (const name of ['window', 'document', 'HTMLElement', 'sessionStorage', 'localStorage']) {
  globalThis[name] = dom.window[name];
}
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: dom.window.navigator });
globalThis.requestAnimationFrame = dom.window.requestAnimationFrame.bind(dom.window);
globalThis.cancelAnimationFrame = dom.window.cancelAnimationFrame.bind(dom.window);
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
window.matchMedia = (media) => ({ matches: false, media, addEventListener() {}, removeEventListener() {} });

const { createRoot } = await import('react-dom/client');
const vite = await createServer({
  root: fileURLToPath(new URL('../', import.meta.url)),
  configFile: false,
  plugins: [react()],
  server: { middlewareMode: true, hmr: false, watch: null },
  appType: 'custom',
  logLevel: 'silent',
});
const { App } = await vite.ssrLoadModule('/src/App.tsx');
const { Markdown } = await vite.ssrLoadModule('/src/Markdown.tsx');
const { HttpTransport, RPCError } = await vite.ssrLoadModule('/src/transport.ts');
const originalFetch = globalThis.fetch;
let root;
let fixture;

function response(result) {
  return new Response(JSON.stringify({ jsonrpc: '2.0', id: 1, result }), {
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(() => {
  delete window.ggDesktop;
  sessionStorage.clear();
  localStorage.clear();
  sessionStorage.setItem('gg.token', 'unit-test-token');
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.getElementById('root'));
  fixture = {
    calls: [],
    failStart: false,
    pendingSteer: null,
    pendingRename: null,
    pendingCreate: null,
    pendingLists: [],
    pendingOpen: new Map(),
    pendingActive: new Map(),
    pendingApproval: null,
    eventStream: null,
    eventRequests: [],
    capabilities: [],
    runStatus: null,
    sessions: ['一', '二'].map((suffix, index) => ({
      sessionId: `s${index + 1}`,
      sessionName: `会话${suffix}`,
      modelName: 'test:model',
      messages: [],
      treeItems: [],
    })),
  };
  globalThis.fetch = async (url, options = {}) => {
    if (String(url).startsWith('/events?')) {
      fixture.eventRequests.push(String(url));
      const stream = new ReadableStream({
        start(controller) {
          fixture.eventStream = controller;
          const abort = () => controller.error(new DOMException('Aborted', 'AbortError'));
          if (options.signal.aborted) abort();
          else options.signal.addEventListener('abort', abort, { once: true });
        },
      });
      return new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } });
    }
    const { method, params } = JSON.parse(options.body);
    fixture.calls.push({ method, params });
    const session = fixture.sessions.find((item) => item.sessionId === params.sessionId);
    switch (method) {
      case 'system.info':
        return response({ protocolVersion: '1.5', capabilities: fixture.capabilities });
      case 'session.list': {
        const items = fixture.sessions.map((item) => ({
          id: item.sessionId,
          name: item.sessionName,
          preview: '',
          messageCount: item.messages.length,
          updatedAt: '2026-10-05T00:00:00Z',
        }));
        if (fixture.pendingLists.length) await fixture.pendingLists.shift();
        return response(items);
      }
      case 'session.open':
        await fixture.pendingOpen.get(params.sessionId);
        return response(session);
      case 'session.get':
        return response(session);
      case 'session.create': {
        if (fixture.pendingCreate) await fixture.pendingCreate;
        const created = {
          sessionId: `s${fixture.sessions.length + 1}`,
          sessionName: params.name || '新会话',
          modelName: 'test:model',
          messages: [],
          treeItems: [],
        };
        fixture.sessions.push(created);
        return response(created);
      }
      case 'session.rename':
        if (fixture.pendingRename) await fixture.pendingRename;
        session.sessionName = params.name.replace(/\u0085+$/u, '');
        return response(session);
      case 'session.action': {
        assert.equal(params.action, 'clone');
        const cloned = { ...session, sessionId: `s${fixture.sessions.length + 1}` };
        fixture.sessions.push(cloned);
        return response(cloned);
      }
      case 'run.start':
        if (fixture.failStart)
          return new Response(
            JSON.stringify({
              jsonrpc: '2.0',
              id: 1,
              error: { code: -1, message: '服务暂时不可用' },
            }),
          );
        return response({ runId: 'run1' });
      case 'run.active':
        return response((await fixture.pendingActive.get(params.sessionId)) ?? null);
      case 'run.get':
        return response(fixture.runStatus);
      case 'run.approve':
        if (fixture.pendingApproval) await fixture.pendingApproval;
        return response({ ok: true });
      case 'run.steer':
        if (fixture.pendingSteer) await fixture.pendingSteer;
        return response({ ok: true });
      default:
        throw new Error(`Unexpected RPC: ${method}`);
    }
  };
});

afterEach(async () => {
  await act(async () => root.unmount());
  globalThis.fetch = originalFetch;
  delete window.ggDesktop;
});

after(async () => {
  await vite.close();
  dom.window.close();
});

async function mountApp() {
  await act(async () => root.render(createElement(App)));
  assert.equal(document.querySelector('.title-editor input').value, '会话一');
}

async function input(element, value) {
  const prototype =
    element.tagName === 'TEXTAREA' ? window.HTMLTextAreaElement.prototype : window.HTMLInputElement.prototype;
  await act(async () => {
    Object.getOwnPropertyDescriptor(prototype, 'value').set.call(element, value);
    element.dispatchEvent(new window.Event('input', { bubbles: true }));
  });
}

async function click(element) {
  assert.ok(element, 'Expected an interactive element');
  await act(async () => element.dispatchEvent(new window.MouseEvent('click', { bubbles: true })));
}

function sessionButton(name) {
  return [...document.querySelectorAll('.session-item')].find(
    (item) => item.querySelector('strong').textContent === name,
  );
}

test('Markdown preserves headings, code, links and tables', async () => {
  const content =
    '## A useful reply\n\n**Clear next steps**\n\n```js\nconst html = "<script>";\n```\n\n[Docs](https://example.com/docs)\n\n| Task | Status |\n| --- | --- |\n| Review | Done |';
  await act(async () => root.render(createElement(Markdown, { content })));
  assert.equal(document.querySelector('h2').textContent, 'A useful reply');
  assert.equal(document.querySelector('strong').textContent, 'Clear next steps');
  assert.match(document.querySelector('pre code').textContent, /<script>/);
  assert.equal(document.querySelector('a').getAttribute('href'), 'https://example.com/docs');
  assert.equal(document.querySelectorAll('table tbody tr').length, 1);
});

test('Untrusted Markdown cannot retain executable markup or navigation payloads', async () => {
  const content =
    '**Keep this text**\n\n<script>alert(1)</script><img src="x" onerror="alert(1)"><a href="javascript:alert(1)">unsafe link</a><svg onload="alert(1)"></svg><form><input autofocus onfocus="alert(1)"></form><style>body{display:none}</style><p style="position:fixed" onclick="alert(1)">Readable text</p>';
  await act(async () => root.render(createElement(Markdown, { content })));
  assert.equal(document.querySelector('strong').textContent, 'Keep this text');
  assert.match(document.querySelector('.markdown-body').textContent, /Readable text/);
  assert.equal(
    document.querySelectorAll(
      'script, svg, form, input, style, [style], [onerror], [onclick], [onload], [onfocus], a[href^="javascript:"]',
    ).length,
    0,
  );
});

test('Markdown cannot impersonate app controls through global CSS classes or IDs', async () => {
  const content = '<div class="sidebar-backdrop" id="prompt">Backdrop</div><p class="toast app-error approval-card">Fake approval</p>';
  await act(async () => root.render(createElement(Markdown, { content })));
  const body = document.querySelector('.markdown-body');
  assert.match(body.textContent, /Backdrop/);
  assert.match(body.textContent, /Fake approval/);
  assert.equal(body.querySelectorAll('[class], [id], [style]').length, 0);
});

test('Desktop Markdown links use the browser bridge for clicks and middle clicks', async () => {
  const opened = [];
  window.ggDesktop = { openExternal: async (url) => opened.push(url) };
  await act(async () => root.render(createElement(Markdown, {
    content: '[**Docs**](https://example.com/docs) [Local service](http://localhost:3000/help)',
  })));
  const click = new window.MouseEvent('click', { bubbles: true, cancelable: true });
  await act(async () => document.querySelector('a strong').dispatchEvent(click));
  assert.equal(click.defaultPrevented, true);
  const middleClick = new window.MouseEvent('auxclick', { bubbles: true, cancelable: true, button: 1 });
  await act(async () => document.querySelectorAll('a')[1].dispatchEvent(middleClick));
  assert.equal(middleClick.defaultPrevented, true);
  assert.deepEqual(opened, ['https://example.com/docs', 'http://localhost:3000/help']);
});

test('Desktop Markdown rejects non-web links and reports browser failures', async () => {
  const opened = [];
  window.ggDesktop = { openExternal: async (url) => { opened.push(url); throw new Error('No browser'); } };
  await act(async () => root.render(createElement(Markdown, {
    content: '[Mail](mailto:team@example.com) [Credentials](https://user:secret@example.com/) [Docs](https://example.com/)',
  })));
  for (const link of document.querySelectorAll('a')) {
    const event = new window.MouseEvent('click', { bubbles: true, cancelable: true });
    await act(async () => link.dispatchEvent(event));
    assert.equal(event.defaultPrevented, true);
    assert.match(document.querySelector('[role="alert"]').textContent, /无法打开链接/);
  }
  assert.deepEqual(opened, ['https://example.com/']);
});

test('Web Markdown links retain normal browser navigation', async () => {
  await act(async () => root.render(createElement(Markdown, { content: '[Docs](https://example.com/)' })));
  let preventedByMarkdown;
  const observe = (event) => {
    preventedByMarkdown = event.defaultPrevented;
    event.preventDefault(); // Do not navigate the jsdom test page.
  };
  document.addEventListener('click', observe, { once: true });
  await act(async () => document.querySelector('a').dispatchEvent(
    new window.MouseEvent('click', { bubbles: true, cancelable: true }),
  ));
  assert.equal(preventedByMarkdown, false);
});

test('A title blur saves without swallowing navigation or replacing the destination on completion', async () => {
  await mountApp();
  let finishRename;
  fixture.pendingRename = new Promise((resolve) => { finishRename = resolve; });
  sessionStorage.setItem('gg.draft.s2', 'Destination draft');
  const title = document.querySelector('.title-editor input');
  await act(async () => title.focus());
  await input(title, 'Renamed session one');
  const destination = sessionButton('会话二');
  await act(async () => destination.focus()); // Browsers blur the title before the click.
  assert.equal(fixture.calls.filter((call) => call.method === 'session.rename').length, 1);
  assert.equal(destination.disabled, false);
  await click(destination);
  assert.equal(title.value, '会话二');
  assert.equal(sessionStorage.getItem('gg.sessionId'), 's2');
  assert.equal(document.querySelector('#prompt').value, 'Destination draft');
  await act(async () => finishRename());
  assert.equal(title.value, '会话二');
  assert.equal(document.querySelector('#prompt').value, 'Destination draft');
  assert.ok(sessionButton('Renamed session one'));
});

async function editSessionTitle(value) {
  const title = document.querySelector('.title-editor input');
  await act(async () => title.focus());
  await input(title, value);
  await act(async () => title.blur());
}

test('An older session list cannot restore a superseded title', async () => {
  await mountApp();
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));

  await editSessionTitle('Updated session one');
  assert.equal(fixture.calls.filter((call) => call.method === 'session.list').length, 2);
  await click(sessionButton('会话二'));
  await editSessionTitle('Updated session two');
  assert.ok(sessionButton('Updated session two'));

  await act(async () => finishList());
  assert.ok(sessionButton('Updated session one'));
  assert.ok(sessionButton('Updated session two'));
  assert.equal(sessionButton('会话二'), undefined);
});

test('An obsolete session list failure cannot replace the current status', async () => {
  await mountApp();
  let failList;
  fixture.pendingLists.push(new Promise((_resolve, reject) => { failList = reject; }));
  await editSessionTitle('First rename');
  await click(sessionButton('会话二'));
  await editSessionTitle('Newer rename');
  assert.ok(sessionButton('Newer rename'));

  await act(async () => failList(new Error('obsolete list request')));
  assert.equal(document.querySelector('[role="alert"]')?.textContent, undefined);
});

test('Only a newer successful list refresh clears an undismissed list error', async () => {
  await mountApp();
  let finishEarlier;
  fixture.pendingLists.push(new Promise((resolve) => { finishEarlier = resolve; }));
  await editSessionTitle('Earlier title');
  let failLatest;
  fixture.pendingLists.push(new Promise((_resolve, reject) => { failLatest = reject; }));
  await editSessionTitle('Latest title');
  await act(async () => failLatest(new Error('list refresh failed')));
  const failure = () => document.querySelector('[role="alert"]')?.textContent;
  assert.match(failure() || '', /list refresh failed/);

  await act(async () => finishEarlier());
  assert.match(failure() || '', /list refresh failed/);
  let finishNext;
  fixture.pendingLists.push(new Promise((resolve) => { finishNext = resolve; }));
  await editSessionTitle('Title after failure');
  assert.match(failure() || '', /list refresh failed/);

  await act(async () => finishNext());
  assert.equal(failure(), undefined);
  assert.ok(sessionButton('Title after failure'));
});

test('A completed run publishes a newer session list than an earlier rename refresh', async () => {
  await mountApp();
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));
  await editSessionTitle('Renamed before the run');
  assert.equal(fixture.calls.filter((call) => call.method === 'session.list').length, 2);

  await input(document.querySelector('#prompt'), 'Start a task');
  await click(document.querySelector('[aria-label="发送消息"]'));
  fixture.sessions[0].messages = [
    { role: 'user', content: 'Start a task' },
    { role: 'assistant', content: 'Run completed' },
  ];
  await publishRunEvent(1, 'run_completed');

  const count = () => sessionButton('Renamed before the run').querySelector('.session-meta').textContent;
  assert.match(count(), /2 条消息/);
  await act(async () => finishList());
  assert.match(count(), /2 条消息/);
});

test('A completed run releases navigation before a delayed sidebar refresh', async () => {
  await mountApp();
  await input(document.querySelector('#prompt'), 'Start a task');
  await click(document.querySelector('[aria-label="发送消息"]'));
  fixture.sessions[0].messages = [{ role: 'assistant', content: 'Final response' }];
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));

  await publishRunEvent(1, 'run_completed');
  assert.match(document.querySelector('.messages').textContent, /Final response/);
  const other = sessionButton('会话二');
  assert.equal(other.disabled, false);
  await click(other);
  assert.equal(document.querySelector('.title-editor input').value, '会话二');

  await act(async () => finishList());
  assert.equal(document.querySelector('.title-editor input').value, '会话二');
});

for (const confirmed of ['Canonical title', '会话一']) {
  test(`The title reflects the daemon's confirmed name ${confirmed} before a list refresh`, async () => {
    await mountApp();
    let finishList;
    fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));

    await editSessionTitle(`${confirmed}\u0085`);
    assert.equal(fixture.sessions[0].sessionName, confirmed);
    assert.equal(document.querySelector('.title-editor input')?.value, confirmed);

    await act(async () => finishList());
    assert.ok(sessionButton(confirmed));
  });
}

test('A delayed list refresh cannot mask a newer title loaded by session.open', async () => {
  await mountApp();
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));
  await editSessionTitle('Locally saved title');
  fixture.sessions[0].sessionName = 'Externally saved title';

  await click(sessionButton('会话二'));
  await click(sessionButton('会话一'));
  assert.equal(document.querySelector('.title-editor input')?.value, 'Externally saved title');
  await editSessionTitle('Locally saved title');
  assert.equal(fixture.sessions[0].sessionName, 'Locally saved title');

  await act(async () => finishList());
});

for (const latest of ['Second title', '会话一']) {
  test(`A later rename persists after a slow earlier write when the new title is ${latest}`, async () => {
    await mountApp();
    let finishFirst;
    fixture.pendingRename = new Promise((resolve) => { finishFirst = resolve; });
    await editSessionTitle('First unfinished write');
    fixture.pendingRename = null;
    await editSessionTitle(latest);

    await act(async () => finishFirst());
    assert.equal(fixture.sessions[0].sessionName, latest);
    assert.equal(document.querySelector('.title-editor input')?.value, latest);
    assert.ok(sessionButton(latest));
  });
}

test('A failed earlier rename does not cancel the next title write', async () => {
  await mountApp();
  let failFirst;
  fixture.pendingRename = new Promise((_resolve, reject) => { failFirst = reject; });
  await editSessionTitle('Earlier title');
  fixture.pendingRename = null;
  await editSessionTitle('Latest title');

  await act(async () => failFirst(new Error('previous write failed')));
  assert.equal(fixture.sessions[0].sessionName, 'Latest title');
  assert.equal(document.querySelector('[role="alert"]')?.textContent, undefined);
  assert.ok(sessionButton('Latest title'));
});


test('A failed latest title can be escaped to the last confirmed write', async () => {
  await mountApp();
  let finishFirst;
  fixture.pendingRename = new Promise((resolve) => { finishFirst = resolve; });
  await editSessionTitle('Confirmed first title');
  let failSecond;
  fixture.pendingRename = new Promise((_resolve, reject) => { failSecond = reject; });
  await editSessionTitle('Unsaved second title');

  await act(async () => finishFirst());
  const title = document.querySelector('.title-editor input');
  assert.equal(title.value, 'Unsaved second title');
  await act(async () => failSecond(new Error('second rename failed')));
  assert.match(document.querySelector('[role="alert"]')?.textContent || '', /second rename failed/);

  await act(async () => title.focus());
  await act(async () => title.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true })));
  assert.equal(title.value, 'Confirmed first title');
  assert.equal(fixture.sessions[0].sessionName, 'Confirmed first title');
  assert.ok(sessionButton('Confirmed first title'));
});

test('A completed rename preserves a new title edit and Escape restores the saved name', async () => {
  await mountApp();
  let finishRename;
  fixture.pendingRename = new Promise((resolve) => { finishRename = resolve; });
  const title = document.querySelector('.title-editor input');
  await act(async () => title.focus());
  await input(title, 'First saved title');
  await act(async () => title.blur());
  await act(async () => title.focus());
  await input(title, 'Second unfinished title');
  await act(async () => finishRename());
  assert.equal(title.value, 'Second unfinished title');
  await act(async () => title.dispatchEvent(
    new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }),
  ));
  assert.equal(title.value, 'First saved title');
  assert.equal(fixture.calls.filter((call) => call.method === 'session.rename').length, 1);
});

for (const outcome of ['resolves', 'rejects']) {
  test(`User navigation wins when the initial session open ${outcome} late`, async () => {
    sessionStorage.setItem('gg.sessionId', 's1');
    sessionStorage.setItem('gg.draft.s2', 'Keep destination draft');
    let finishOpen;
    fixture.pendingOpen.set('s1', new Promise((resolve, reject) => {
      finishOpen = outcome === 'resolves' ? resolve : () => reject(new Error('late initial open'));
    }));
    await act(async () => root.render(createElement(App)));
    assert.ok(fixture.calls.some((call) => call.method === 'session.open' && call.params.sessionId === 's1'));
    await click(sessionButton('会话二'));
    assert.equal(document.querySelector('.title-editor input')?.value, '会话二');

    await act(async () => finishOpen());
    assert.equal(document.querySelector('.title-editor input')?.value, '会话二');
    assert.equal(document.querySelector('#prompt')?.value, 'Keep destination draft');
    assert.equal(sessionStorage.getItem('gg.sessionId'), 's2');
  });
}

test('A late active run from the initial session does not attach after navigation', async () => {
  fixture.capabilities = ['run.reattach'];
  let finishActiveRun;
  fixture.pendingActive.set('s1', new Promise((resolve) => { finishActiveRun = resolve; }));
  await mountApp();
  await click(sessionButton('会话二'));
  assert.equal(document.querySelector('.title-editor input')?.value, '会话二');

  await act(async () => finishActiveRun({
    id: 'previous-session-run', sessionId: 's1', done: false, firstSequence: 1, lastSequence: 0,
    pendingApprovals: [],
  }));
  assert.deepEqual(fixture.eventRequests, []);
  assert.equal(document.querySelector('.title-editor input')?.value, '会话二');
});

test('The initial session attaches its active run when the selection is still current', async () => {
  fixture.capabilities = ['run.reattach'];
  fixture.pendingActive.set('s1', Promise.resolve({
    id: 'restored-run', sessionId: 's1', done: false, firstSequence: 1, lastSequence: 2,
    pendingApprovals: [{ id: 'restored-approval', request: { toolName: 'write', summary: 'Pending write' } }],
  }));
  await mountApp();
  assert.deepEqual(fixture.eventRequests, ['/events?runId=restored-run&after=0']);
  assert.match(document.querySelector('.approval-card')?.textContent || '', /Pending write/);
});

test('The initial session failure is visible if no other selection takes over', async () => {
  let failOpen;
  fixture.pendingOpen.set('s1', new Promise((_resolve, reject) => { failOpen = reject; }));
  await act(async () => root.render(createElement(App)));
  await act(async () => failOpen(new Error('initial session failed')));
  assert.match(document.querySelector('[role="alert"]')?.textContent || '', /initial session failed/);
});

test('A rename from a failed connection cannot overwrite its startup error', async () => {
  fixture.capabilities = ['run.reattach'];
  let failActive;
  fixture.pendingActive.set('s1', new Promise((_resolve, reject) => { failActive = reject; }));
  await mountApp();

  let failRename;
  fixture.pendingRename = new Promise((_resolve, reject) => { failRename = reject; });
  await editSessionTitle('Rename on the failed connection');
  await act(async () => failActive(new Error('initial active run check failed')));
  assert.match(document.querySelector('[role="alert"]')?.textContent || '', /active run check failed/);

  await act(async () => failRename(new Error('late rename failed')));
  assert.match(document.querySelector('[role="alert"]')?.textContent || '', /active run check failed/);
});

test('A failed connection cannot leave its selected session visible under the next server', async () => {
  fixture.capabilities = ['run.reattach'];
  sessionStorage.setItem('gg.draft.s1', 'Previous server draft');
  let failActive;
  fixture.pendingActive.set('s1', new Promise((_resolve, reject) => { failActive = reject; }));
  await mountApp();
  await act(async () => failActive(new Error('initial active run check failed')));
  assert.match(document.querySelector('[role="alert"]')?.textContent || '', /active run check failed/);

  fixture.sessions = [{ sessionId: 's3', sessionName: 'Other server', modelName: 'test:model', messages: [], treeItems: [] }];
  let finishOpen;
  fixture.pendingOpen.set('s3', new Promise((resolve) => { finishOpen = resolve; }));
  await input(document.querySelector('#endpoint'), 'http://second.test');
  await act(async () => document.querySelector('.connect-form').dispatchEvent(
    new window.Event('submit', { bubbles: true, cancelable: true }),
  ));
  assert.equal(document.querySelector('.title-editor input')?.value, undefined);
  assert.equal(document.querySelector('#prompt')?.value, '');

  await act(async () => finishOpen());
  assert.equal(document.querySelector('.title-editor input')?.value, 'Other server');
  assert.equal(sessionStorage.getItem('gg.sessionId'), 's3');
});

test('A disposed desktop bridge lookup cannot start another connection', async () => {
  const connection = { endpoint: '', token: 'desktop-token', workspace: '/fixture' };
  let finishFirstLookup;
  const firstLookup = new Promise((resolve) => { finishFirstLookup = resolve; });
  let lookups = 0;
  window.ggDesktop = { getConnection: () => ++lookups === 1 ? firstLookup : Promise.resolve(connection) };
  await act(async () => root.render(createElement(StrictMode, null, createElement(App))));
  assert.equal(lookups, 2);
  assert.equal(document.querySelector('.title-editor input')?.value, '会话一');

  let finishOpen;
  fixture.pendingOpen.set('s2', new Promise((resolve) => { finishOpen = resolve; }));
  await click(sessionButton('会话二'));
  await act(async () => finishFirstLookup(connection));
  assert.equal(fixture.calls.filter((call) => call.method === 'system.info').length, 1);

  await act(async () => finishOpen());
  assert.equal(document.querySelector('.title-editor input')?.value, '会话二');
});

for (const trigger of ['button', 'shortcut']) {
  test(`Creating the first session by ${trigger} carries over the draft and restores it after reload`, async () => {
    fixture.sessions = [];
    await act(async () => root.render(createElement(App)));
    await input(document.querySelector('#prompt'), 'Draft before the first session');
    if (trigger === 'button') {
      await click(document.querySelector('.new-session-button'));
    } else {
      await act(async () => window.dispatchEvent(
        new window.KeyboardEvent('keydown', { key: 'n', ctrlKey: true, bubbles: true, cancelable: true }),
      ));
    }
    assert.equal(document.querySelector('#prompt').value, 'Draft before the first session');
    assert.equal(sessionStorage.getItem('gg.draft.s1'), 'Draft before the first session');
    assert.equal(sessionStorage.getItem('gg.draft.new'), null);
    await act(async () => root.unmount());
    root = createRoot(document.getElementById('root'));
    await act(async () => root.render(createElement(App)));
    assert.equal(document.querySelector('#prompt').value, 'Draft before the first session');
  });
}

test('New sessions default to coding and reject stale profile preferences', async () => {
  sessionStorage.setItem('gg.profile', 'garbage');
  await mountApp();
  assert.equal(document.querySelector('[aria-label="新会话模式"]').value, 'coding');
  await click(document.querySelector('.new-session-button'));
  assert.deepEqual(fixture.calls.find((call) => call.method === 'session.create').params, {
    name: '', profile: 'coding',
  });
});

for (const trigger of ['button', 'shortcut', 'first message']) {
  test(`The personal selector applies to session creation by ${trigger} and survives reload`, async () => {
    fixture.sessions = [];
    await act(async () => root.render(createElement(App)));
    const selector = document.querySelector('[aria-label="新会话模式"]');
    assert.equal(selector.value, 'coding');
    await act(async () => {
      selector.value = 'personal';
      selector.dispatchEvent(new window.Event('change', { bubbles: true }));
    });
    assert.equal(sessionStorage.getItem('gg.profile'), 'personal');
    assert.equal(fixture.calls.filter((call) => call.method === 'session.create').length, 0);
    await act(async () => root.unmount());
    root = createRoot(document.getElementById('root'));
    await act(async () => root.render(createElement(App)));
    assert.equal(document.querySelector('[aria-label="新会话模式"]').value, 'personal');
    if (trigger === 'button') {
      await click(document.querySelector('.new-session-button'));
    } else if (trigger === 'shortcut') {
      await act(async () => window.dispatchEvent(
        new window.KeyboardEvent('keydown', { key: 'n', ctrlKey: true, bubbles: true, cancelable: true }),
      ));
    } else {
      await input(document.querySelector('#prompt'), 'Hello personal assistant');
      await click(document.querySelector('[aria-label="发送消息"]'));
      assert.ok(fixture.calls.some((call) => call.method === 'run.start'));
    }
    assert.deepEqual(fixture.calls.find((call) => call.method === 'session.create').params, {
      name: '', profile: 'personal',
    });
  });
}

test('Creating another session keeps the previous session draft separate', async () => {
  await mountApp();
  await input(document.querySelector('#prompt'), 'Draft for session one');
  await click(document.querySelector('.new-session-button'));
  assert.equal(document.querySelector('#prompt').value, '');
  await click(sessionButton('会话一'));
  assert.equal(document.querySelector('#prompt').value, 'Draft for session one');
});

test('A new session releases navigation before a delayed sidebar refresh', async () => {
  await mountApp();
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));

  await click(document.querySelector('.new-session-button'));
  assert.equal(sessionStorage.getItem('gg.sessionId'), 's3');
  const other = sessionButton('会话二');
  assert.equal(other.disabled, false);
  await click(other);
  assert.equal(sessionStorage.getItem('gg.sessionId'), 's2');

  await act(async () => finishList());
  assert.ok(sessionButton('新会话'));
});

test('A cloned session can be used before a delayed sidebar refresh', async () => {
  await mountApp();
  let finishList;
  fixture.pendingLists.push(new Promise((resolve) => { finishList = resolve; }));

  await click(document.querySelector('[aria-label="复制会话"]'));
  assert.equal(sessionStorage.getItem('gg.sessionId'), 's3');
  await input(document.querySelector('#prompt'), 'Continue in the copy');
  const send = document.querySelector('[aria-label="发送消息"]');
  assert.equal(send.disabled, false);
  await click(send);
  assert.equal(fixture.calls.find((call) => call.method === 'run.start')?.params.sessionId, 's3');

  await act(async () => finishList());
  assert.equal(document.querySelectorAll('.session-item').length, 3);
});

test('Switching sessions and remounting restore each session draft independently', async () => {
  await mountApp();
  await input(document.querySelector('#prompt'), 'Draft for session one');
  await click(sessionButton('会话二'));
  assert.equal(document.querySelector('#prompt').value, '');
  await input(document.querySelector('#prompt'), 'Draft for session two');
  await click(sessionButton('会话一'));
  assert.equal(document.querySelector('#prompt').value, 'Draft for session one');
  await act(async () => root.unmount());
  root = createRoot(document.getElementById('root'));
  await mountApp();
  assert.equal(document.querySelector('#prompt').value, 'Draft for session one');
  await click(sessionButton('会话二'));
  assert.equal(document.querySelector('#prompt').value, 'Draft for session two');
});

test('Escape cancels a title edit without sending a rename request', async () => {
  await mountApp();
  const title = document.querySelector('.title-editor input');
  await input(title, 'Do not save this title');
  await act(async () => {
    title.focus();
    title.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  });
  assert.equal(title.value, '会话一');
  assert.equal(fixture.calls.filter((call) => call.method === 'session.rename').length, 0);
});

test('A failed send restores the prompt and does not display an unsent message', async () => {
  await mountApp();
  fixture.failStart = true;
  await input(document.querySelector('#prompt'), 'Keep this request for retry');
  await click(document.querySelector('[aria-label="发送消息"]'));
  assert.equal(document.querySelector('#prompt').value, 'Keep this request for retry');
  assert.match(document.querySelector('[role="alert"]').textContent, /服务暂时不可用/);
  assert.equal(document.querySelectorAll('.user-bubble').length, 0);
});

test('The first message starts while the new session sidebar refresh is pending', async () => {
  fixture.sessions = [];
  await act(async () => root.render(createElement(App)));
  let failList;
  fixture.pendingLists.push(new Promise((_resolve, reject) => { failList = reject; }));
  await input(document.querySelector('#prompt'), 'Send my first request');
  await click(document.querySelector('[aria-label="发送消息"]'));

  const start = fixture.calls.find((call) => call.method === 'run.start');
  assert.equal(start?.params.sessionId, 's1');
  assert.match(document.querySelector('.user-bubble').textContent, /Send my first request/);

  await act(async () => failList(new Error('sidebar temporarily unavailable')));
  assert.match(document.querySelector('[role="alert"]').textContent, /sidebar temporarily unavailable/);
  assert.match(document.querySelector('.user-bubble').textContent, /Send my first request/);
  assert.equal(document.querySelector('#prompt').value, '');
  await click(document.querySelector('[aria-label="关闭错误提示"]'));
  assert.equal(document.querySelector('[role="alert"]'), null);
});

test('A sidebar refresh failure cannot replace a failed send', async () => {
  fixture.sessions = [];
  await act(async () => root.render(createElement(App)));
  let failList;
  fixture.pendingLists.push(new Promise((_resolve, reject) => { failList = reject; }));
  fixture.failStart = true;
  await input(document.querySelector('#prompt'), 'Keep the request after the send fails');
  await click(document.querySelector('[aria-label="发送消息"]'));
  await act(async () => failList(new Error('sidebar temporarily unavailable')));

  assert.match(document.querySelector('[role="alert"]').textContent, /服务暂时不可用/);
  assert.equal(document.querySelector('#prompt').value, 'Keep the request after the send fails');
  await click(document.querySelector('[aria-label="关闭错误提示"]'));
  assert.match(document.querySelector('[role="alert"]').textContent, /sidebar temporarily unavailable/);
});

for (const [edit, replacement] of [
  ['another instruction', 'A second instruction still being drafted'],
  ['an added newline', 'First instruction\n'],
]) {
  test(`A late steer acknowledgement preserves ${edit}`, async () => {
    await mountApp();
    await input(document.querySelector('#prompt'), 'Start a task');
    await click(document.querySelector('[aria-label="发送消息"]'));
    assert.equal(document.querySelector('.user-bubble').textContent, 'Start a task');
    assert.ok(document.querySelector('.composer.is-running'));
    let resolveSteer;
    fixture.pendingSteer = new Promise((resolve) => { resolveSteer = resolve; });
    await input(document.querySelector('#prompt'), 'First instruction');
    await click([...document.querySelectorAll('.run-actions button')].find((button) => button.textContent === '补充要求'));
    await input(document.querySelector('#prompt'), replacement);
    await act(async () => resolveSteer());
    assert.equal(document.querySelector('#prompt').value, replacement);
    assert.equal(fixture.calls.find((call) => call.method === 'run.steer').params.text, 'First instruction');
  });
}

test('A draft typed during automatic session creation follows that session', async () => {
  fixture.sessions = [];
  await act(async () => root.render(createElement(App)));
  let finishCreate;
  fixture.pendingCreate = new Promise((resolve) => { finishCreate = resolve; });

  await input(document.querySelector('#prompt'), 'Start the first session');
  await click(document.querySelector('[aria-label="发送消息"]'));
  await input(document.querySelector('#prompt'), 'Text drafted during startup');
  await act(async () => finishCreate());

  assert.equal(document.querySelector('#prompt').value, 'Text drafted during startup');
  assert.equal(sessionStorage.getItem('gg.draft.s1'), 'Text drafted during startup');
  assert.equal(sessionStorage.getItem('gg.draft.new'), null);
});

test('A late steer acknowledgement clears only the draft from its originating session', async () => {
  await mountApp();
  const repeated = 'Same text in each draft';
  sessionStorage.setItem('gg.draft.s2', repeated);

  await input(document.querySelector('#prompt'), 'Start a task');
  await click(document.querySelector('[aria-label="发送消息"]'));
  let finishSteer;
  fixture.pendingSteer = new Promise((resolve) => { finishSteer = resolve; });
  await input(document.querySelector('#prompt'), repeated);
  await click([...document.querySelectorAll('.run-actions button')].find((button) => button.textContent === '补充要求'));

  await publishRunEvent(1, 'run_completed');
  await click(sessionButton('会话二'));
  assert.equal(document.querySelector('#prompt').value, repeated);
  await act(async () => finishSteer());

  assert.equal(document.querySelector('#prompt').value, repeated);
  assert.equal(sessionStorage.getItem('gg.draft.s2'), repeated);
  await click(sessionButton('会话一'));
  assert.equal(document.querySelector('#prompt').value, '');
});

async function publishRunEvent(sequence, type, fields = {}) {
  const event = { id: String(sequence), sessionId: 's1', runId: 'run1', sequence, type, ...fields };
  await act(async () => fixture.eventStream.enqueue(
    new TextEncoder().encode('event: event\ndata: ' + JSON.stringify(event) + '\n\n'),
  ));
}

test('A previous approval RPC completing cannot clear a newer SSE approval', async () => {
  await mountApp();
  await input(document.querySelector('#prompt'), 'Run two tools');
  await click(document.querySelector('[aria-label="发送消息"]'));
  const first = { id: 'a1', request: { toolName: 'first tool', summary: 'First approval' } };
  const next = { id: 'a2', request: { toolName: 'second tool', summary: 'Second approval' } };
  await publishRunEvent(1, 'approval_requested', { approval: first });
  let finishApproval;
  fixture.pendingApproval = new Promise((resolve) => { finishApproval = resolve; });
  const approvalButton = () => document.querySelector('.approval-actions .primary');
  await click(approvalButton());
  assert.equal(fixture.calls.find((call) => call.method === 'run.approve').params.approvalId, first.id);
  await publishRunEvent(2, 'approval_resolved', { approval: first });
  await publishRunEvent(3, 'approval_requested', { approval: next });
  assert.match(document.querySelector('.approval-card').textContent, /Second approval/);
  await act(async () => finishApproval());
  assert.match(document.querySelector('.approval-card')?.textContent || '', /Second approval/);
  assert.equal(approvalButton().disabled, false);
});

test('An expired run stream restores the session and resumes at the retained event boundary', async () => {
  fixture.capabilities = ['run.reattach'];
  await mountApp();
  const user = { role: 'user', content: 'Watch the run' };
  await input(document.querySelector('#prompt'), user.content);
  await click(document.querySelector('[aria-label="发送消息"]'));
  fixture.sessions[0].messages = [user, { role: 'assistant', content: 'Persisted partial reply' }];
  const pending = { id: 'pending', request: { toolName: 'resumed tool', summary: 'Retained approval' } };
  fixture.runStatus = {
    id: 'run1', sessionId: 's1', done: false, firstSequence: 6, lastSequence: 8,
    pendingApprovals: [pending],
  };
  const error = { code: -32005, message: 'events expired', data: { code: 'event_history_expired' } };
  await act(async () => fixture.eventStream.enqueue(
    new TextEncoder().encode('event: error\ndata: ' + JSON.stringify(error) + '\n\n'),
  ));
  assert.deepEqual(fixture.eventRequests, ['/events?runId=run1&after=0', '/events?runId=run1&after=5']);
  assert.match(document.body.textContent, /Persisted partial reply/);
  assert.match(document.querySelector('.approval-card').textContent, /Retained approval/);

  fixture.sessions[0].messages = [user, { role: 'assistant', content: 'Persisted final reply' }];
  await publishRunEvent(9, 'run_completed');
  assert.match(document.body.textContent, /Persisted final reply/);
  assert.equal(document.querySelector('.composer.is-running'), null);
  assert.equal(document.querySelector('.approval-card'), null);
});

function runEventFrame(type, sequence, runId = 'run1') {
  return new TextEncoder().encode('event: event\ndata: ' + JSON.stringify({ type, sequence, runId }) + '\n\n');
}

test('Run stream surfaces event callback failures without reconnecting', async () => {
  const failure = new Error('event consumer failed');
  let requests = 0;
  let cancelled = false;
  globalThis.fetch = async () => {
    if (++requests > 1) return new Response('', { status: 401 });
    return new Response(new ReadableStream({
      start(controller) { controller.enqueue(runEventFrame('run_started', 1)); },
      cancel() { cancelled = true; },
    }));
  };
  const transport = new HttpTransport('http://fixture.test', 'token');

  await assert.rejects(
    transport.watchRun('run1', 0, () => { throw failure; }, AbortSignal.timeout(2_000)),
    (error) => error === failure,
  );
  assert.equal(requests, 1);
  assert.equal(cancelled, true);
});

test('Run stream rejects an invalid event sequence before delivering it', async () => {
  const events = [];
  let cancelled = false;
  globalThis.fetch = async () => new Response(new ReadableStream({
    start(controller) { controller.enqueue(runEventFrame('run_completed', 'invalid')); },
    cancel() { cancelled = true; },
  }));
  const transport = new HttpTransport('http://fixture.test', 'token');

  await assert.rejects(
    transport.watchRun('run1', 0, (event) => events.push(event), AbortSignal.timeout(2_000)),
    (error) => error instanceof RPCError && error.code === 'protocol_error',
  );
  assert.deepEqual(events, []);
  assert.equal(cancelled, true);
});

test('Run stream resumes after the last delivered event when the body disconnects', async () => {
  let disconnect;
  const requests = [];
  globalThis.fetch = async (url) => {
    requests.push(new URL(url).searchParams.get('after'));
    if (requests.length > 1) return new Response(runEventFrame('run_completed', 2));
    return new Response(new ReadableStream({
      start(controller) {
        controller.enqueue(runEventFrame('run_started', 1));
        disconnect = () => controller.error(new Error('connection lost'));
      },
    }));
  };
  const transport = new HttpTransport('http://fixture.test', 'token');
  const events = [];
  const cursor = await transport.watchRun('run1', 0, (event) => {
    events.push(event.sequence);
    if (event.sequence === 1) disconnect();
  }, AbortSignal.timeout(2_000));

  assert.equal(cursor, 2);
  assert.deepEqual(events, [1, 2]);
  assert.deepEqual(requests, ['0', '1']);
});

test('Run stream keeps validated sequence and terminal state if a callback edits the event', async () => {
  let requests = 0;
  globalThis.fetch = async (url) => {
    requests++;
    return String(url).endsWith('/rpc') ? response({ done: true }) : new Response(runEventFrame('run_completed', 5));
  };
  const transport = new HttpTransport('http://fixture.test', 'token');
  const cursor = await transport.watchRun('run1', 0, (event) => {
    event.sequence = NaN;
    event.type = 'run_started';
  }, AbortSignal.timeout(2_000));

  assert.equal(cursor, 5);
  assert.equal(requests, 1);
});

test('Run stream reports an event error even while body cancellation is pending', async (t) => {
  let finishCancelling;
  const cancellation = new Promise((resolve) => { finishCancelling = resolve; });
  t.after(finishCancelling);
  globalThis.fetch = async () => new Response(new ReadableStream({
    start(controller) { controller.enqueue(runEventFrame('run_completed', 'invalid')); },
    cancel() { return cancellation; },
  }));
  const transport = new HttpTransport('http://fixture.test', 'token');

  // If cleanup gates this rejection, resolve it after the assertion fails.
  const timeout = new AbortController();
  let timer;
  try {
    const bounded = new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error('body cancellation blocked the event error')), 500);
    });
    await assert.rejects(
      Promise.race([transport.watchRun('run1', 0, () => {}, timeout.signal), bounded]),
      (error) => error instanceof RPCError && error.code === 'protocol_error',
    );
  } finally {
    clearTimeout(timer);
    timeout.abort();
  }
});

test('Run stream rejects events for a different run before advancing the cursor', async () => {
  globalThis.fetch = async () => new Response(runEventFrame('run_completed', 1, 'other-run'));
  const transport = new HttpTransport('http://fixture.test', 'token');
  const events = [];
  await assert.rejects(
    transport.watchRun('run1', 0, (event) => events.push(event), AbortSignal.timeout(2_000)),
    (error) => error instanceof RPCError && error.code === 'protocol_error',
  );
  assert.deepEqual(events, []);
});

test('Run stream rejects a blank event type before delivery', async () => {
  globalThis.fetch = async (url) => String(url).endsWith('/rpc')
    ? response({ done: true })
    : new Response(runEventFrame('  ', 1));
  const transport = new HttpTransport('http://fixture.test', 'token');
  const events = [];
  await assert.rejects(
    transport.watchRun('run1', 0, (event) => events.push(event), AbortSignal.timeout(2_000)),
    (error) => error instanceof RPCError && error.code === 'protocol_error',
  );
  assert.deepEqual(events, []);
});
