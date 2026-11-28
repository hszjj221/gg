import { useCallback, useRef, useSyncExternalStore } from 'react';

type DraftEdit = string | ((current: string) => string);

function draftKey(sessionId?: string): string {
  return `gg.draft.${sessionId || 'new'}`;
}

export function useSessionDraft(sessionId?: string) {
  const listeners = useRef(new Set<() => void>());
  const subscribe = useCallback((notify: () => void) => {
    const subscribers = listeners.current;
    subscribers.add(notify);
    return () => { subscribers.delete(notify); };
  }, []);
  const prompt = useSyncExternalStore(subscribe, () => sessionStorage.getItem(draftKey(sessionId)) ?? '');

  function notify() {
    for (const listener of listeners.current) listener();
  }

  function editDraft(sessionId: string | undefined, edit: DraftEdit) {
    const key = draftKey(sessionId);
    const current = sessionStorage.getItem(key) ?? '';
    const value = typeof edit === 'string' ? edit : edit(current);
    if (current === value) return;
    sessionStorage.setItem(key, value);
    notify();
  }

  function bindNewDraft(sessionId: string) {
    const unboundKey = draftKey();
    const unbound = sessionStorage.getItem(unboundKey);
    if (unbound === null) return;
    sessionStorage.setItem(draftKey(sessionId), unbound);
    sessionStorage.removeItem(unboundKey);
    notify();
  }

  return { prompt, setPrompt: (value: string) => editDraft(sessionId, value), editDraft, bindNewDraft };
}
