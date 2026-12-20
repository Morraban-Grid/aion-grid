import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { challengeOf } from './pkce';
import { createSession, safeReturn, type SessionDeps } from './session';

const origin = 'http://localhost:5173';
const tokens = { access_token: 'the-access', id_token: 'the-id', expires_in: 900 };

function setup(answer: () => Response = () => Response.json(tokens)) {
  const went: string[] = [];
  const frames: { url: string; removed: boolean; source: object }[] = [];
  const exchange = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(async () =>
    answer(),
  );
  const deps: SessionDeps = {
    origin,
    fetch: exchange as unknown as typeof fetch,
    storage: sessionStorage,
    navigate: (url) => went.push(url),
    frame: (url) => {
      const frame = { url, removed: false, source: {} };
      frames.push(frame);
      return { source: frame.source as Window, remove: () => (frame.removed = true) };
    },
  };
  return { session: createSession(deps), went, frames, exchange };
}

const query = (url: string) => new URL(url).searchParams;

async function login(context: ReturnType<typeof setup>, returnTo = '/tasks') {
  await context.session.start(returnTo);
  const state = query(context.went.at(-1) as string).get('state') as string;
  return context.session.complete(new URLSearchParams({ code: 'the-code', state }));
}

const message = (source: object, data: object, from = origin) =>
  window.dispatchEvent(
    new MessageEvent('message', { data, origin: from, source: source as Window }),
  );

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});
afterEach(() => vi.useRealTimers());

describe('AC-043-01 the way to Hydra', () => {
  it('asks for a code with PKCE, a random state and the audience', async () => {
    const context = setup();
    await context.session.start('/tasks');
    await context.session.start('/tasks');
    expect(context.went, 'the browser leaves once').toHaveLength(1);
    const url = new URL(context.went[0] as string);
    expect(url.origin + url.pathname).toBe(`${origin}/oauth2/auth`);
    const asked = url.searchParams;
    expect(asked.get('client_id')).toBe('aion-dashboard');
    expect(asked.get('response_type')).toBe('code');
    expect(asked.get('redirect_uri')).toBe(`${origin}/auth/callback`);
    expect(asked.get('audience')).toBe('aion-api');
    expect(asked.get('scope')).toContain('openid');
    expect(asked.get('code_challenge_method')).toBe('S256');
    const stored = JSON.parse(sessionStorage.getItem(`aion-auth:${asked.get('state')}`) as string);
    expect(asked.get('code_challenge')).toBe(await challengeOf(stored.verifier));
    expect(stored.returnTo).toBe('/tasks');
  });

  it('computes the challenge of the example of RFC 7636', async () => {
    expect(await challengeOf('dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk')).toBe(
      'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM',
    );
  });
});

describe('AC-043-05 the callback', () => {
  it('exchanges the code and keeps the tokens in memory only', async () => {
    const context = setup();
    expect(await login(context)).toBe('/tasks');
    expect(context.session.token()).toBe('the-access');
    const [url, init] = context.exchange.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`${origin}/oauth2/token`);
    const body = init.body as URLSearchParams;
    expect(body.get('grant_type')).toBe('authorization_code');
    expect(body.get('code')).toBe('the-code');
    expect(body.get('code_verifier')).toHaveLength(43);
    expect(sessionStorage).toHaveLength(0);
    expect(localStorage).toHaveLength(0);
  });

  it.each([[{ code: 'c', state: 'unknown' }], [{ error: 'access_denied' }], [{ code: 'c' }]])(
    'refuses %o',
    async (params) => {
      const context = setup();
      await context.session.start('/');
      await expect(context.session.complete(new URLSearchParams(params))).rejects.toThrow();
      expect(context.session.token()).toBeNull();
      expect(context.exchange).not.toHaveBeenCalled();
    },
  );

  it('says when Hydra refuses the code', async () => {
    const context = setup(() => new Response('{}', { status: 400 }));
    await expect(login(context)).rejects.toThrow();
    expect(context.session.token()).toBeNull();
  });

  it.each(['https://evil.example/', '//evil.example', '/\\evil.example', '/auth/login', ''])(
    'never returns to %s',
    (address) => expect(safeReturn(address)).toBe('/'),
  );
});

describe('AC-043-07 renewal', () => {
  async function loggedIn() {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
    const context = setup();
    await login(context);
    return context;
  }

  const frameOf = async (context: ReturnType<typeof setup>, wait = 840_000) => {
    await vi.advanceTimersByTimeAsync(wait);
    await vi.waitFor(() => expect(context.frames).toHaveLength(1));
    return context.frames[0] as (typeof context.frames)[number];
  };

  it('gets a new token in a frame one minute before the end', async () => {
    const context = await loggedIn();
    await vi.advanceTimersByTimeAsync(839_000);
    expect(context.frames).toHaveLength(0);
    const frame = await frameOf(context, 1_000);
    const state = query(frame.url).get('state');
    context.exchange.mockResolvedValueOnce(Response.json({ ...tokens, access_token: 'the-next' }));
    message({}, { type: 'aion-auth', callback: `?code=x&state=${state}` });
    message(frame.source, { type: 'aion-auth', callback: `?code=x&state=${state}` }, 'https://x');
    expect(context.exchange, 'only the frame of the dashboard is heard').toHaveBeenCalledTimes(1);
    message(frame.source, { type: 'aion-auth', callback: `?code=x&state=${state}` });
    await vi.waitFor(() => expect(context.session.token()).toBe('the-next'));
    expect(frame.removed).toBe(true);
    expect(context.went).toHaveLength(1);
  });

  it('goes to the login when the session has ended', async () => {
    const context = await loggedIn();
    const frame = await frameOf(context);
    message(frame.source, { type: 'aion-auth', loginRequired: true });
    await vi.waitFor(() => expect(context.went).toHaveLength(2));
    expect(context.session.token()).toBeNull();
    expect(frame.removed).toBe(true);
  });

  it('gives up on a silent frame after 15 seconds', async () => {
    const context = await loggedIn();
    const frame = await frameOf(context);
    await vi.advanceTimersByTimeAsync(15_000);
    expect(frame.removed).toBe(true);
    expect(context.went).toHaveLength(1);
    expect(sessionStorage).toHaveLength(0);
  });
});

describe('AC-043-08 logout', () => {
  it('forgets the token and ends the session of Hydra', async () => {
    const context = setup();
    await login(context);
    context.session.logout();
    expect(context.session.token()).toBeNull();
    const url = new URL(context.went.at(-1) as string);
    expect(url.pathname).toBe('/oauth2/sessions/logout');
    expect(url.searchParams.get('id_token_hint')).toBe('the-id');
    expect(url.searchParams.get('post_logout_redirect_uri')).toBe(`${origin}/`);
  });
});
