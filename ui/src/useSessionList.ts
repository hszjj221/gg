import { useCallback, useEffect, useRef, useState } from 'react';
import type { API } from './transport';
import type { SessionSummary } from './types';

interface ListConnection {
  client: API;
  requested: number;
  published: number;
}

export function useSessionList() {
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [refreshFailure, setRefreshFailure] = useState<{ request: number; cause: unknown } | null>(null);
  const connection = useRef<ListConnection | null>(null);

  useEffect(() => () => { connection.current = null; }, []);

  const setListClient = useCallback((client: API | null) => {
    connection.current = client ? { client, requested: 0, published: 0 } : null;
    setRefreshFailure(null);
  }, []);

  const loadSessions = useCallback(async (client: API, mode: 'connect' | 'refresh' = 'connect') => {
    const scope = connection.current;
    if (scope?.client !== client) return;

    const request = ++scope.requested;
    const canPublish = () => scope === connection.current && request > scope.published;
    let items: SessionSummary[];
    try {
      items = await client.listSessions();
    } catch (cause) {
      if (!canPublish()) return;
      if (mode === 'connect') throw cause;
      if (request === scope.requested) setRefreshFailure({ request, cause });
      return;
    }
    if (!canPublish()) return;
    scope.published = request;
    setSessions(items);
    setRefreshFailure((failure) => failure && failure.request < request ? null : failure);
    return items;
  }, []);

  const refreshSessions = useCallback((client: API) => {
    void loadSessions(client, 'refresh');
  }, [loadSessions]);

  const dismissRefreshFailure = useCallback(() => setRefreshFailure(null), []);

  return { sessions, setListClient, loadSessions, refreshSessions, refreshFailure, dismissRefreshFailure };
}
