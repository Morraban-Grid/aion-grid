import { useMutation } from '@tanstack/react-query';
import { useEffect, type FormEvent } from 'react';

import { Button } from '@/components/ui/button';
import { useAuth } from '@/lib/auth/context';

import {
  gone,
  Refused,
  Unanswered,
  useChallenge,
  useGo,
  useSearch,
  useStartAgain,
} from './challenge';
import { Screen, Waiting } from './screen';

function explain(status: number, retryAfter: string | null): string {
  if (status === 401) return 'The email or the password is not right.';
  if (status === 429) return `Too many attempts. Try again in ${retryAfter ?? '60'} seconds.`;
  if (gone(status)) return 'This login is no longer valid.';
  return 'Aion cannot be reached. Try again.';
}

const field =
  'w-full rounded-md border border-border bg-background px-3 py-2 text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none';

export function Login() {
  const { api, host } = useAuth();
  const challenge = useSearch().get('login_challenge') ?? '';

  // Where to go when Hydra already knows the person, or null when the password is needed.
  const known = useChallenge('login', challenge, async () => {
    const state = await api.GET('/auth/login', {
      params: { query: { login_challenge: challenge } },
    });
    if (!state.data) throw new Refused(state.response.status);
    if (!state.data.skip) return null;
    const answer = await api.POST('/auth/login', { body: { login_challenge: challenge } });
    if (!answer.data) throw new Refused(answer.response.status);
    return answer.data.redirect_to;
  });

  const login = useMutation({
    mutationFn: async (form: FormData) => {
      const answer = await api.POST('/auth/login', {
        body: {
          login_challenge: challenge,
          email: String(form.get('email')),
          password: String(form.get('password')),
        },
      });
      if (!answer.data) {
        const { status, headers } = answer.response;
        throw new Error(explain(status, headers.get('retry-after')));
      }
      return answer.data.redirect_to;
    },
  });

  useStartAgain(challenge === '' && !host.inFrame);
  useGo(known.data ?? login.data);
  const needsPassword = known.data === null;
  // The frame that renews the token never shows the form (ADR-0141).
  useEffect(() => {
    if (host.inFrame && (needsPassword || known.error || challenge === '')) {
      host.tellParent({ loginRequired: true });
    }
  }, [host, needsPassword, known.error, challenge]);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    login.mutate(new FormData(event.currentTarget));
  }

  let content = <Waiting />;
  if (known.error) {
    content = <Unanswered error={known.error} retry={() => void known.refetch()} />;
  } else if (needsPassword && !host.inFrame) {
    // The message of a fetch that never answered is not for the person.
    const failure =
      login.error && (login.error instanceof TypeError ? explain(503, null) : login.error.message);
    content = (
      <form onSubmit={submit} className="space-y-3 text-left">
        <label className="block text-sm font-medium">
          Email
          <input
            className={field}
            name="email"
            type="email"
            autoComplete="username"
            required
            autoFocus
          />
        </label>
        <label className="block text-sm font-medium">
          Password
          <input
            className={field}
            name="password"
            type="password"
            autoComplete="current-password"
            required
          />
        </label>
        {failure && <p role="alert">{failure}</p>}
        <Button type="submit" className="w-full" disabled={login.isPending || !!login.data}>
          Log in
        </Button>
      </form>
    );
  }
  return <Screen>{content}</Screen>;
}
