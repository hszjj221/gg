import type { ArtifactMeta, ArtifactPublishResult, ArtifactView, RunEvent, RunStatus, SessionSummary, SessionUpdate, Snapshot, SystemInfo, WaitResult } from './types';

export const protocolVersion = '1.5';

export class RPCError extends Error {
  constructor(
    message: string,
    readonly code = 'internal_error',
    readonly retryable = false,
    readonly numericCode?: number,
  ) {
    super(message);
    this.name = 'RPCError';
  }
}

class EventCallbackError extends Error {
  constructor(cause: unknown) {
    super('Run event callback failed', { cause });
  }
}

type ErrorPayload = { code?: number; message?: string; data?: { code?: string; retryable?: boolean } };

function decodeRPCError(error: ErrorPayload, fallbackMessage: string): RPCError {
  return new RPCError(error.message || fallbackMessage, error.data?.code, error.data?.retryable, error.code);
}

export interface Transport {
  call<T>(method: string, params?: Record<string, unknown>): Promise<T>;
  workspaceLabel(): Promise<string>;
  watchRun(runId: string, afterSequence: number, onEvent: (event: RunEvent) => void, signal: AbortSignal): Promise<number>;
}

export class HttpTransport implements Transport {
  constructor(
    private readonly endpoint: string,
    private readonly token: string,
    private readonly label?: string,
  ) {}

  async call<T>(method: string, params: Record<string, unknown> = {}): Promise<T> {
    const response = await fetch(`${this.endpoint.replace(/\/$/, '')}/rpc`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${this.token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ jsonrpc: '2.0', id: crypto.randomUUID(), method, params }),
    });
    if (!response.ok) throw new Error(`Server returned HTTP ${response.status}`);
    const payload = (await response.json()) as {
      result?: T;
      error?: ErrorPayload;
    };
    if (payload.error) {
      throw decodeRPCError(payload.error, 'Request failed');
    }
    return payload.result as T;
  }

  async workspaceLabel(): Promise<string> {
    return this.label || this.endpoint || window.location.origin;
  }

  async watchRun(runId: string, afterSequence: number, onEvent: (event: RunEvent) => void, signal: AbortSignal): Promise<number> {
    let after = afterSequence;
    let retryDelay = 250;
    while (!signal.aborted) {
      const cursorBeforeConnect = after;
      try {
        const terminal = await this.consumeRunStream(runId, after, signal, (event) => {
          const sequence = event.sequence;
          try {
            onEvent(event);
          } catch (cause) {
            throw new EventCallbackError(cause);
          }
          after = Math.max(after, sequence);
        });
        if (terminal) return after;
        const status = await this.call<RunStatus>('run.get', { runId });
        if (status.done) return after;
      } catch (cause) {
        if (cause instanceof EventCallbackError) throw cause.cause;
        if (signal.aborted || isAbortError(cause)) throw abortError();
        if (cause instanceof RPCError) throw cause;
      }
      if (after > cursorBeforeConnect) retryDelay = 250;
      await abortableDelay(retryDelay, signal);
      retryDelay = Math.min(retryDelay * 2, 5000);
    }
    throw abortError();
  }

  private async consumeRunStream(
    runId: string,
    afterSequence: number,
    signal: AbortSignal,
    onEvent: (event: RunEvent) => void,
  ): Promise<boolean> {
    const base = this.endpoint.replace(/\/$/, '');
    const query = new URLSearchParams({ runId, after: String(afterSequence) });
    const expectedRunId = runId.trim();
    const response = await fetch(`${base}/events?${query}`, {
      headers: {
        Accept: 'text/event-stream',
        Authorization: `Bearer ${this.token}`,
        'Cache-Control': 'no-cache',
      },
      signal,
    });
    if (!response.ok) {
      if (response.status >= 500) throw new Error(`Server returned HTTP ${response.status}`);
      throw new RPCError(`Server returned HTTP ${response.status}`, 'http_error', false, response.status);
    }
    if (!response.body) throw new Error('Server returned an empty event stream');

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    try {
      while (true) {
        const { value, done } = await reader.read();
        buffer += decoder.decode(value, { stream: !done });
        let boundary = findSSEBoundary(buffer);
        while (boundary) {
          const frame = buffer.slice(0, boundary.index);
          buffer = buffer.slice(boundary.index + boundary.length);
          const event = parseSSEFrame(frame, expectedRunId);
          if (event) {
            const terminal = isTerminalEvent(event);
            onEvent(event);
            if (terminal) return true;
          }
          boundary = findSSEBoundary(buffer);
        }
        if (done) return false;
      }
    } finally {
      // Closing the body also ends a pending HTTP stream when parsing or
      // delivery fails. Cleanup preserves the original stream outcome.
      void reader.cancel().catch(() => {});
      reader.releaseLock();
    }
  }
}

export class API {
  private capabilities = new Set<string>();

  constructor(readonly transport: Transport) {}

  setCapabilities(capabilities: string[]) {
    this.capabilities = new Set(capabilities);
  }

  supports(capability: string) {
    return this.capabilities.has(capability);
  }

  systemInfo() {
    return this.transport.call<SystemInfo>('system.info');
  }

  listSessions() {
    return this.transport.call<SessionSummary[]>('session.list');
  }

  createSession(name = '', profile = '') {
    return this.transport.call<Snapshot>('session.create', { name, profile });
  }

  openSession(sessionId: string) {
    return this.transport.call<Snapshot>('session.open', { sessionId });
  }

  getSession(sessionId: string) {
    return this.transport.call<Snapshot>('session.get', { sessionId });
  }

  renameSession(sessionId: string, name: string) {
    return this.transport.call<Snapshot>('session.rename', { sessionId, name });
  }

  sessionAction(sessionId: string, action: 'tree' | 'fork' | 'clone', nodeId = '') {
    return this.transport.call<SessionUpdate>('session.action', { sessionId, action, nodeId });
  }

  startRun(sessionId: string, prompt: string, requireApproval = true) {
    return this.transport.call<{ runId: string }>('run.start', { sessionId, prompt, requireApproval });
  }

  async waitRun(runId: string, afterSequence: number): Promise<WaitResult> {
    const result = await this.transport.call<{ events: RunEvent[] | null; done: boolean }>(
      'run.wait', { runId, afterSequence },
    );
    // A completed run with no remaining events serializes a nil Go slice.
    return { ...result, events: result.events === null ? [] : result.events };
  }

  runStatus(runId: string) {
    return this.transport.call<RunStatus>('run.get', { runId });
  }

  activeRun(sessionId: string) {
    return this.transport.call<RunStatus | null>('run.active', { sessionId });
  }

  watchRun(runId: string, afterSequence: number, onEvent: (event: RunEvent) => void, signal: AbortSignal) {
    return this.transport.watchRun(runId, afterSequence, onEvent, signal);
  }

  cancelRun(runId: string) {
    return this.transport.call<{ ok: boolean }>('run.cancel', { runId });
  }

  approve(runId: string, approvalId: string, allow: boolean) {
    return this.transport.call<{ ok: boolean }>('run.approve', { runId, approvalId, allow });
  }

  steer(sessionId: string, text: string, followUp = false) {
    return this.transport.call<{ ok: boolean }>('run.steer', { sessionId, text, followUp });
  }

  listArtifacts() {
    return this.transport.call<ArtifactMeta[]>('artifact.list');
  }

  getArtifact(artifactId: string) {
    return this.transport.call<ArtifactView>('artifact.get', { artifactId });
  }

  publishArtifact(artifactId: string) {
    return this.transport.call<ArtifactPublishResult>('artifact.publish', { artifactId });
  }
}

function findSSEBoundary(buffer: string): { index: number; length: number } | null {
  const match = /\r?\n\r?\n/.exec(buffer);
  return match ? { index: match.index, length: match[0].length } : null;
}

function parseSSEFrame(frame: string, runId: string): RunEvent | null {
  let eventType = 'message';
  const data: string[] = [];
  for (const line of frame.split(/\r?\n/)) {
    if (line.startsWith(':')) continue;
    const separator = line.indexOf(':');
    const field = separator < 0 ? line : line.slice(0, separator);
    const value = separator < 0 ? '' : line.slice(separator + 1).replace(/^ /, '');
    if (field === 'event') eventType = value;
    if (field === 'data') data.push(value);
  }
  if (data.length === 0) return null;
  let payload: unknown;
  try {
    payload = JSON.parse(data.join('\n'));
  } catch {
    throw invalidRunEvent();
  }
  if (eventType !== 'event' && eventType !== 'error') return null;
  if (payload === null || typeof payload !== 'object' || Array.isArray(payload)) throw invalidRunEvent();
  if (eventType === 'error') {
    throw decodeRPCError(payload as ErrorPayload, 'Event stream failed');
  }
  const event = payload as Partial<RunEvent>;
  if (event.runId !== runId || typeof event.type !== 'string' || !event.type.trim() ||
      typeof event.sequence !== 'number' || !Number.isSafeInteger(event.sequence) || event.sequence <= 0) {
    throw invalidRunEvent();
  }
  return event as RunEvent;
}

function invalidRunEvent() {
  return new RPCError('Server returned an invalid event', 'protocol_error');
}

function isTerminalEvent(event: RunEvent) {
  return event.type === 'run_completed' || event.type === 'run_failed' || event.type === 'run_canceled';
}

export function isAbortError(cause: unknown) {
  return cause instanceof Error && cause.name === 'AbortError';
}

function abortError() {
  const error = new Error('Operation aborted');
  error.name = 'AbortError';
  return error;
}

function abortableDelay(milliseconds: number, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    if (signal.aborted) {
      reject(abortError());
      return;
    }
    const onAbort = () => {
      window.clearTimeout(timer);
      reject(abortError());
    };
    const timer = window.setTimeout(() => {
      signal.removeEventListener('abort', onAbort);
      resolve();
    }, milliseconds);
    signal.addEventListener('abort', onAbort, { once: true });
  });
}
