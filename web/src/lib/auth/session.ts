// The session of the person in the browser: Authorization Code with PKCE against Hydra, with the
// tokens in memory only (ADR-0138) and renewed in a hidden frame (ADR-0141).
import { challengeOf, randomString } from './pkce';

const clientId = 'aion-dashboard';
const audience = 'aion-api';
const scopes =
  'openid tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write ' +
  'audit:read queues:read queues:write workers:read events:read';
const storagePrefix = 'aion-auth:';
const renewBeforeMs = 60_000;
const frameTimeoutMs = 15_000;
export const messageType = 'aion-auth';

export interface SessionDeps {
  origin: string;
  fetch: typeof fetch;
  // Lasts for the visit: only the state, the verifier and the page to return to.
  storage: Storage;
  navigate: (url: string) => void;
  frame: (url: string) => { source: Window | null; remove: () => void };
}

export type Session = ReturnType<typeof createSession>;

// Only a page of the dashboard, and never one of the login itself.
export function safeReturn(address: string): string {
  return /^\/(?![/\\])/.test(address) && !address.startsWith('/auth/') ? address : '/';
}

export function createSession(deps: SessionDeps) {
  let tokens: { access: string; id: string } | null = null;
  let leaving = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // Told when the token changes, and when it is forgotten.
  const listeners = new Set<() => void>();
  const changed = () => listeners.forEach((listener) => listener());

  async function authorizationUrl(returnTo: string) {
    const state = randomString();
    const verifier = randomString();
    deps.storage.setItem(storagePrefix + state, JSON.stringify({ verifier, returnTo }));
    const query = new URLSearchParams({
      client_id: clientId,
      response_type: 'code',
      redirect_uri: `${deps.origin}/auth/callback`,
      scope: scopes,
      audience,
      state,
      code_challenge: await challengeOf(verifier),
      code_challenge_method: 'S256',
    });
    return { state, url: `${deps.origin}/oauth2/auth?${query}` };
  }

  // Takes what was stored for a state, once.
  function take(state: string): { verifier: string; returnTo: string } {
    const stored = deps.storage.getItem(storagePrefix + state);
    deps.storage.removeItem(storagePrefix + state);
    if (!stored) throw new Error('unknown state');
    return JSON.parse(stored);
  }

  function forget() {
    clearTimeout(timer);
    tokens = null;
    changed();
  }

  async function start(returnTo: string) {
    if (leaving) return;
    leaving = true;
    forget();
    deps.navigate((await authorizationUrl(safeReturn(returnTo))).url);
  }

  async function complete(params: URLSearchParams): Promise<string> {
    const state = params.get('state');
    const code = params.get('code');
    if (params.has('error') || !state || !code) throw new Error('the login was not completed');
    const { verifier, returnTo } = take(state);
    const response = await deps.fetch(`${deps.origin}/oauth2/token`, {
      method: 'POST',
      body: new URLSearchParams({
        grant_type: 'authorization_code',
        client_id: clientId,
        redirect_uri: `${deps.origin}/auth/callback`,
        code,
        code_verifier: verifier,
      }),
    });
    if (!response.ok) throw new Error('the code was refused');
    const answer = (await response.json()) as {
      access_token: string;
      id_token: string;
      expires_in: number;
    };
    tokens = { access: answer.access_token, id: answer.id_token };
    leaving = false;
    clearTimeout(timer);
    timer = setTimeout(renew, Math.max(answer.expires_in * 1000 - renewBeforeMs, 0));
    changed();
    return returnTo;
  }

  // Runs the same flow in a hidden frame. The pages of the frame answer with messages.
  async function renew() {
    const { state, url } = await authorizationUrl('/');
    const frame = deps.frame(url);
    const finish = () => {
      window.removeEventListener('message', heard);
      clearTimeout(giveUp);
      frame.remove();
    };
    const heard = (event: MessageEvent) => {
      if (event.origin !== deps.origin || event.source !== frame.source) return;
      if (event.data?.type !== messageType) return;
      finish();
      if (event.data.loginRequired) {
        deps.storage.removeItem(storagePrefix + state);
        void start(window.location.pathname);
      } else {
        // A failure leaves the old token: the 401 of the API starts the login again.
        complete(new URLSearchParams(event.data.callback)).catch(() => {});
      }
    };
    const giveUp = setTimeout(() => {
      finish();
      deps.storage.removeItem(storagePrefix + state);
    }, frameTimeoutMs);
    window.addEventListener('message', heard);
  }

  function logout() {
    const hint = tokens?.id;
    forget();
    leaving = true;
    const query = new URLSearchParams({ post_logout_redirect_uri: `${deps.origin}/` });
    if (hint) query.set('id_token_hint', hint);
    deps.navigate(`${deps.origin}/oauth2/sessions/logout?${query}`);
  }

  function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => void listeners.delete(listener);
  }

  return { token: () => tokens?.access ?? null, subscribe, start, complete, logout };
}

// The session of a real browser.
export function browserSession(): Session {
  return createSession({
    origin: window.location.origin,
    fetch: (...args) => window.fetch(...args),
    storage: window.sessionStorage,
    navigate: (url) => window.location.assign(url),
    frame: (url) => {
      const frame = document.createElement('iframe');
      frame.hidden = true;
      frame.title = 'Session renewal';
      frame.src = url;
      document.body.append(frame);
      return { source: frame.contentWindow, remove: () => frame.remove() };
    },
  });
}
