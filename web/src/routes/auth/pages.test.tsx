import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { me, next, openApp, problem, type Answers } from '@/test/app';
import { systemPrefers } from '@/test/system';

const nextAddress = 'http://localhost:3000/next';
const unknown = () => Response.json({ skip: false });
const loginPage = '/auth/login?login_challenge=c1';

beforeEach(() => {
  systemPrefers(false);
  window.scrollTo = () => {};
  vi.unstubAllGlobals();
});

async function fill(answers: Answers) {
  const app = openApp(loginPage, {
    token: null,
    answers: { 'GET /auth/login': unknown, ...answers },
  });
  fireEvent.change(await screen.findByLabelText('Email'), { target: { value: 'ana@example.com' } });
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'the password' } });
  fireEvent.click(screen.getByRole('button', { name: 'Log in' }));
  return app;
}

describe('AC-043-02 the login form', () => {
  it('sends email and password with the challenge and follows the answer', async () => {
    const app = await fill({ 'POST /auth/login': next });
    await waitFor(() => expect(app.host.go).toHaveBeenCalledWith(nextAddress));
    expect(app.calls.at(-1)?.body).toEqual({
      login_challenge: 'c1',
      email: 'ana@example.com',
      password: 'the password',
    });
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument();
  });
});

describe('AC-043-03 failures of the login', () => {
  it.each([
    [problem(401), 'The email or the password is not right.'],
    [problem(429, { 'retry-after': '42' }), 'Too many attempts. Try again in 42 seconds.'],
    [problem(503), 'Aion cannot be reached. Try again.'],
    [problem(409), 'This login is no longer valid.'],
  ])('says what happened', async (answer, text) => {
    const app = await fill({ 'POST /auth/login': answer });
    expect(await screen.findByRole('alert')).toHaveTextContent(text);
    expect(screen.getByLabelText('Email')).toHaveValue('ana@example.com');
    expect(app.host.go).not.toHaveBeenCalled();
  });

  it('offers to try again when the challenge cannot be read', async () => {
    let tries = 0;
    openApp(loginPage, {
      token: null,
      answers: { 'GET /auth/login': () => (tries++ ? unknown() : problem(503)()) },
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
    expect(await screen.findByLabelText('Email')).toBeInTheDocument();
  });

  it('starts again after a challenge that was used', async () => {
    const app = openApp(loginPage, { token: null, answers: { 'GET /auth/login': problem(404) } });
    fireEvent.click(await screen.findByRole('button', { name: 'Start again' }));
    expect(app.session.start).toHaveBeenCalledWith('/');
  });
});

describe('AC-043-04 nothing to ask', () => {
  it('answers a challenge that Hydra already knows', async () => {
    const app = openApp(loginPage, {
      token: null,
      answers: {
        'GET /auth/login': () => Response.json({ skip: true }),
        'POST /auth/login': next,
      },
    });
    await waitFor(() => expect(app.host.go).toHaveBeenCalledWith(nextAddress));
    expect(app.calls.map((c) => c.method)).toEqual(['GET', 'POST']);
    expect(app.calls[1]?.body).toEqual({ login_challenge: 'c1' });
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
  });

  it('accepts the consent', async () => {
    const app = openApp('/auth/consent?consent_challenge=c2', {
      token: null,
      answers: { 'POST /auth/consent': next },
    });
    await waitFor(() => expect(app.host.go).toHaveBeenCalledWith(nextAddress));
    expect(app.calls).toHaveLength(1);
    expect(app.calls[0]?.body).toEqual({ consent_challenge: 'c2', accept: true });
  });

  it.each(['/auth/login', '/auth/consent'])('starts again at %s', async (path) => {
    const app = openApp(path, { token: null });
    await waitFor(() => expect(app.session.start).toHaveBeenCalledWith('/'));
  });

  it('asks the whole page for the password, not the frame', async () => {
    const app = openApp(loginPage, {
      token: null,
      inFrame: true,
      answers: { 'GET /auth/login': unknown },
    });
    await waitFor(() => expect(app.host.tellParent).toHaveBeenCalledWith({ loginRequired: true }));
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument();
  });
});

describe('AC-043-05 the callback page', () => {
  it('completes the login and returns to the page', async () => {
    const app = openApp('/auth/callback?code=a&state=b', { token: 'the-token' });
    await waitFor(() => expect(app.router.state.location.pathname).toBe('/queues'));
    expect(app.session.complete).toHaveBeenCalledTimes(1);
    expect(String(app.session.complete.mock.calls[0]?.[0])).toBe('code=a&state=b');
    expect(app.router.history.location.search).toBe('');
  });

  it('says that it failed and offers to start again', async () => {
    const app = openApp('/auth/callback?error=access_denied', { token: null });
    app.session.complete.mockRejectedValue(new Error('no'));
    fireEvent.click(await screen.findByRole('button', { name: 'Start again' }));
    expect(app.session.start).toHaveBeenCalledWith('/');
  });

  it('gives the answer of a frame to the dashboard', async () => {
    const app = openApp('/auth/callback?code=a&state=b', { token: null, inFrame: true });
    await waitFor(() =>
      expect(app.host.tellParent).toHaveBeenCalledWith({ callback: '?code=a&state=b' }),
    );
    expect(app.session.complete).not.toHaveBeenCalled();
  });
});

describe('AC-043-08 the logout page', () => {
  it('accepts the logout of Hydra', async () => {
    const app = openApp('/auth/logout?logout_challenge=c3', {
      token: null,
      answers: { 'POST /auth/logout': next },
    });
    await waitFor(() => expect(app.host.go).toHaveBeenCalledWith(nextAddress));
    expect(app.calls[0]?.body).toEqual({ logout_challenge: 'c3' });
  });
});

describe('AC-043-06 a logged in person', () => {
  it('is asked to log in by every other page', async () => {
    const app = openApp('/tasks?x=1', { token: null });
    await waitFor(() => expect(app.session.start).toHaveBeenCalledWith('/tasks?x=1'));
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument();
    expect(app.calls).toEqual([]);
  });

  it('sees their email and role, and can log out', async () => {
    const app = openApp('/', { answers: { 'GET /auth/me': me } });
    expect(await screen.findByText('ana@example.com')).toBeInTheDocument();
    expect(screen.getByText('viewer')).toBeInTheDocument();
    expect(app.calls.find((c) => c.path === '/auth/me')?.token).toBe('Bearer the-token');
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }));
    expect(app.session.logout).toHaveBeenCalled();
  });

  it('logs in again after a 401 of the API', async () => {
    const app = openApp('/', { answers: { 'GET /auth/me': problem(401) } });
    await waitFor(() => expect(app.session.start).toHaveBeenCalled());
  });

  it('can leave when the account is not active', async () => {
    const app = openApp('/', { answers: { 'GET /auth/me': problem(403) } });
    expect(await screen.findByText('Your account is not active.')).toHaveAttribute('role', 'alert');
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }));
    expect(app.session.logout).toHaveBeenCalled();
  });
});

describe('AC-043-09 keyboard and screen readers', () => {
  it('labels the fields and submits with the form', async () => {
    openApp(loginPage, { token: null, answers: { 'GET /auth/login': unknown } });
    const email = await screen.findByLabelText('Email');
    expect(email).toHaveAttribute('type', 'email');
    expect(email).toHaveAttribute('autocomplete', 'username');
    expect(email).toHaveFocus();
    const password = screen.getByLabelText('Password');
    expect(password).toHaveAttribute('type', 'password');
    expect(password).toHaveAttribute('autocomplete', 'current-password');
    expect(screen.getByRole('button', { name: 'Log in' })).toHaveAttribute('type', 'submit');
    expect(screen.getByRole('main')).toBeInTheDocument();
  });
});
