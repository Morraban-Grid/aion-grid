// The pages that answer a challenge of Hydra without asking anything.
import { useQuery } from '@tanstack/react-query';
import { useRouterState } from '@tanstack/react-router';
import { useEffect } from 'react';

import { useAuth } from '@/lib/auth/context';

import { Problem, Screen, Waiting } from './screen';

// A challenge that Hydra does not know or has used.
export const gone = (status: number) => status === 404 || status === 409;

export function useSearch() {
  return new URLSearchParams(useRouterState({ select: (state) => state.location.searchStr }));
}

export function useStartAgain(when: boolean) {
  const { session } = useAuth();
  useEffect(() => {
    if (when) void session.start('/');
  }, [when, session]);
}

// Asks once for each challenge and keeps the answer, so that a challenge is answered once.
export function useChallenge<T>(name: string, challenge: string, ask: () => Promise<T>) {
  return useQuery({
    queryKey: [name, challenge],
    queryFn: ask,
    enabled: challenge !== '',
    staleTime: Infinity,
  });
}

export class Refused extends Error {
  status: number;
  constructor(status: number) {
    super(`refused with ${status}`);
    this.status = status;
  }
}

export function Unanswered({ error, retry }: { error: Error; retry: () => void }) {
  const { session } = useAuth();
  return error instanceof Refused && gone(error.status) ? (
    <Problem
      text="This login is no longer valid."
      action="Start again"
      onClick={() => void session.start('/')}
    />
  ) : (
    <Problem text="Aion cannot be reached. Try again." action="Try again" onClick={retry} />
  );
}

export function useGo(url: string | undefined | null) {
  const { host } = useAuth();
  useEffect(() => {
    if (url) host.go(url);
  }, [url, host]);
}

function Answered({
  name,
  parameter,
  answer,
}: {
  name: string;
  parameter: string;
  answer: (challenge: string) => Promise<string>;
}) {
  const challenge = useSearch().get(parameter) ?? '';
  const query = useChallenge(name, challenge, () => answer(challenge));
  useStartAgain(challenge === '');
  useGo(query.data);
  return (
    <Screen>
      {query.error ? (
        <Unanswered error={query.error} retry={() => void query.refetch()} />
      ) : (
        <Waiting />
      )}
    </Screen>
  );
}

export function Consent() {
  const { api } = useAuth();
  return (
    <Answered
      name="consent"
      parameter="consent_challenge"
      answer={async (challenge) => {
        // The only client is the dashboard itself, which asks for no consent (ADR-0138).
        const { data, response } = await api.POST('/auth/consent', {
          body: { consent_challenge: challenge, accept: true },
        });
        if (!data) throw new Refused(response.status);
        return data.redirect_to;
      }}
    />
  );
}

export function Logout() {
  const { api } = useAuth();
  return (
    <Answered
      name="logout"
      parameter="logout_challenge"
      answer={async (challenge) => {
        const { data, response } = await api.POST('/auth/logout', {
          body: { logout_challenge: challenge },
        });
        if (!data) throw new Refused(response.status);
        return data.redirect_to;
      }}
    />
  );
}
