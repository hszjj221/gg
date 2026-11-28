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
  const connection = useRef<ListConnection | null>(null);

  useEffect(() => () => { connection.current = null; }, []);

  const setListClient = useCallback((client: API | null) => {
    connection.current = client ? { client, requested: 0, published: 0 } : null;
  }, []);

  const loadSessions = useCallback(async (client: API) => {
    const scope = connection.current;
    if (scope?.client !== client) return;

    const request = ++scope.requested;
    const canPublish = () => scope === connection.current && request > scope.published;
    let items: SessionSummary[];
    try {
      items = await client.listSessions();
    } catch (cause) {
      if (canPublish()) throw cause;
      return;
    }
    if (!canPublish()) return;
    scope.published = request;
    setSessions(items);
    return items;
  }, []);

  return { sessions, setListClient, loadSessions };
}
