// The live updates of the screens (ADR-0142): one stream of Server-Sent Events read with fetch, so
// that it carries the token. An event only says what is old; the screens read it again.
import type { Session } from '@/lib/auth/session';

export type Keys = string[][];

const everything: Keys = [['tasks'], ['task'], ['queues']];
const readEveryMs = 1000;
const firstWaitMs = 1000;
const longestWaitMs = 30_000;

export interface FollowOptions {
  url: string;
  fetch: typeof window.fetch;
  session: Pick<Session, 'token' | 'subscribe'>;
  onChange: (keys: Keys) => void;
  onUnauthorized: () => void;
}

function madeOld(type: string, data: unknown): Keys {
  if (type === 'queue.stats') return [['queues']];
  if (type !== 'task.status_changed') return [];
  const id = (data as { data?: { task_id?: unknown } } | null)?.data?.task_id;
  return typeof id === 'string' ? [['tasks'], ['task', id]] : [['tasks'], ['task']];
}

// Starts to follow and returns the way to stop.
export function followEvents(options: FollowOptions): () => void {
  const { session } = options;
  const pending = new Map<string, string[]>();
  let flushTimer: ReturnType<typeof setTimeout> | undefined;
  let lastRead = -Infinity;
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let wait = firstWaitMs;
  let connection: AbortController | null = null;
  let connectedBefore = false;

  function flush() {
    flushTimer = undefined;
    lastRead = Date.now();
    const keys = [...pending.values()];
    pending.clear();
    options.onChange(keys);
  }

  function changed(keys: Keys) {
    for (const key of keys) pending.set(key.join('/'), key);
    if (pending.size === 0 || flushTimer !== undefined) return;
    const left = lastRead + readEveryMs - Date.now();
    if (left <= 0) flush();
    else flushTimer = setTimeout(flush, left);
  }

  function close() {
    clearTimeout(retryTimer);
    connection?.abort();
    connection = null;
  }

  function retry() {
    close();
    retryTimer = setTimeout(connect, wait);
    wait = Math.min(wait * 2, longestWaitMs);
  }

  // Returns false when the stream says that events were lost.
  function hear(message: string): boolean {
    let type = '';
    let data = '';
    for (const line of message.split('\n')) {
      if (line.startsWith('event:')) type = line.slice(6).trim();
      if (line.startsWith('data:')) data += line.slice(5).trim();
    }
    if (type === 'stream.reset') return false;
    try {
      changed(madeOld(type, JSON.parse(data)));
    } catch {
      // A comment or a message that is not JSON says nothing.
    }
    return true;
  }

  async function read(body: ReadableStream<Uint8Array>) {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return;
      const messages = (buffer + decoder.decode(value, { stream: true })).split('\n\n');
      buffer = messages.pop() ?? '';
      if (!messages.every(hear)) return;
    }
  }

  async function connect() {
    close();
    const token = session.token();
    if (!token) return;
    const current = new AbortController();
    connection = current;
    try {
      const response = await options.fetch(options.url, {
        headers: { Authorization: `Bearer ${token}` },
        signal: current.signal,
      });
      if (current !== connection) return;
      if (response.status === 401) return options.onUnauthorized();
      if (response.status === 403) return;
      if (!response.ok || !response.body) return retry();
      wait = firstWaitMs;
      // Whatever happened while there was no stream is read again.
      if (connectedBefore) changed(everything);
      connectedBefore = true;
      await read(response.body);
    } catch {
      // The network failed, or the stream was closed on purpose.
    }
    if (current === connection) retry();
  }

  // A new token opens a new stream; no token closes it.
  const unsubscribe = session.subscribe(() => {
    wait = firstWaitMs;
    void connect();
  });
  void connect();

  return () => {
    unsubscribe();
    clearTimeout(flushTimer);
    close();
  };
}
