import { useCallback, useEffect, useRef, useState } from 'react';
import { isAbortError, RPCError, type API } from './transport';
import type { Approval, RunEvent, RunStatus, SessionSummary, Snapshot } from './types';

interface ToolLog {
  id: string;
  name: string;
  text: string;
  status: 'running' | 'done' | 'error';
}

interface LiveRun {
  runID: string;
  streamText: string;
  toolLogs: ToolLog[];
  approval: Approval | null;
}

interface RunSubscription {
  client: API;
  runID: string;
  controller: AbortController;
  approvalsInFlight: Set<string>;
}

interface Options {
  onSnapshot(snapshot: Snapshot): void;
  onSessions(sessions: SessionSummary[]): void;
  onError(cause: unknown): void;
  onNotice(message: string): void;
}

const idle: LiveRun = { runID: '', streamText: '', toolLogs: [], approval: null };

export function useLiveRun({ onSnapshot, onSessions, onError, onNotice }: Options) {
  const [run, setRun] = useState<LiveRun>(idle);
  const [approvingID, setApprovingID] = useState<string | null>(null);
  const current = useRef<RunSubscription | null>(null);

  const detach = useCallback(() => {
    const subscription = current.current;
    current.current = null;
    subscription?.controller.abort();
  }, []);

  useEffect(() => detach, [detach]);

  const reset = useCallback(() => {
    detach();
    setRun(idle);
    setApprovingID(null);
  }, [detach]);

  const attach = useCallback(async (client: API, status: RunStatus) => {
    detach();
    const { id: runID, sessionId } = status;
    const controller = new AbortController();
    const subscription: RunSubscription = { client, runID, controller, approvalsInFlight: new Set() };
    current.current = subscription;
    const attached = () => current.current === subscription;
    setRun({ ...idle, runID, approval: status.pendingApprovals[0] || null });
    setApprovingID(null);

    let after = 0;
    try {
      while (attached()) {
        try {
          await client.watchRun(runID, after, (event) => {
            if (!attached()) return;
            setRun((previous) => applyRunEvent(previous, event));
            if (event.type === 'agent_event' && event.agent?.type === 'user_message') {
              onNotice('补充要求已交给 gg。');
            } else if (event.type === 'run_failed') {
              onError(event.error || '任务未能完成，请重试。');
            } else if (event.type === 'run_canceled') {
              onNotice('任务已停止，已生成的内容会保留。');
            }
          }, controller.signal);
          break;
        } catch (cause) {
          if (!attached() || isAbortError(cause)) return;
          if (!(cause instanceof RPCError) || cause.code !== 'event_history_expired') throw cause;
          if (!client.supports('run.reattach')) {
            const snapshot = await client.getSession(sessionId);
            if (!attached()) return;
            onSnapshot(snapshot);
            onError('部分实时事件已过期，已恢复最新会话内容。');
            break;
          }

          const [snapshot, latest] = await Promise.all([client.getSession(sessionId), client.runStatus(runID)]);
          if (!attached()) return;
          onSnapshot(snapshot);
          setRun({ ...idle, runID, approval: latest.pendingApprovals[0] || null });
          onError('部分实时事件已过期，已从最新会话状态恢复。');
          if (latest.done) break;
          after = Math.max(0, latest.firstSequence - 1);
        }
      }
    } catch (cause) {
      if (attached()) onError(cause);
    } finally {
      if (!attached()) return;
      try {
        const snapshot = await client.getSession(sessionId);
        if (!attached()) return;
        onSnapshot(snapshot);
        const sessions = await client.listSessions();
        if (attached()) onSessions(sessions);
      } catch (cause) {
        if (attached()) onError(cause);
      } finally {
        if (attached()) reset();
      }
    }
  }, [detach, onError, onNotice, onSessions, onSnapshot, reset]);

  async function approve(allow: boolean) {
    const subscription = current.current;
    const approval = run.approval;
    if (!subscription || !approval || subscription.approvalsInFlight.has(approval.id)) return;
    const { approvalsInFlight, client, runID } = subscription;
    approvalsInFlight.add(approval.id);
    setApprovingID(approval.id);
    try {
      await client.approve(runID, approval.id, allow);
      if (current.current === subscription) {
        setRun((previous) => resolveApproval(previous, approval.id));
      }
    } catch (cause) {
      if (current.current === subscription) onError(cause);
    } finally {
      approvalsInFlight.delete(approval.id);
      if (current.current === subscription) {
        setApprovingID((id) => (id === approval.id ? null : id));
      }
    }
  }

  async function cancel() {
    const subscription = current.current;
    if (!subscription) return;
    try {
      await subscription.client.cancelRun(subscription.runID);
    } catch (cause) {
      if (current.current === subscription) onError(cause);
    }
  }

  return {
    ...run,
    approving: approvingID !== null && approvingID === run.approval?.id,
    attach,
    reset,
    approve,
    cancel,
  };
}

function resolveApproval(run: LiveRun, approvalID: string): LiveRun {
  return run.approval?.id === approvalID ? { ...run, approval: null } : run;
}

function applyRunEvent(run: LiveRun, event: RunEvent): LiveRun {
  if (event.type === 'approval_requested' && event.approval) {
    return { ...run, approval: event.approval };
  }
  if (event.type === 'approval_resolved' && event.approval) {
    return resolveApproval(run, event.approval.id);
  }
  if (event.type !== 'agent_event' || !event.agent) return run;

  const agent = event.agent;
  switch (agent.type) {
    case 'text_delta':
      return { ...run, streamText: run.streamText + (agent.text || '') };
    case 'tool_call_start':
      return {
        ...run,
        toolLogs: [...run.toolLogs, {
          id: agent.toolCallId || event.id,
          name: agent.toolName || 'tool',
          text: agent.summary || '',
          status: 'running',
        }],
      };
    case 'tool_call_finish':
      return {
        ...run,
        toolLogs: run.toolLogs.map((log) => log.id === agent.toolCallId ? {
          ...log,
          text: agent.details || agent.summary || log.text,
          status: agent.isError ? 'error' : 'done',
        } : log),
      };
    default:
      return run;
  }
}
