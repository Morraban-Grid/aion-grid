import { useQuery } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import { useEffect, useState } from 'react';

import { useAuth } from '@/lib/auth/context';

import { Problem, Screen, Waiting } from './screen';

export function Callback() {
  const { session, host } = useAuth();
  const router = useRouter();
  // The address the page opened with: leaving it must not exchange again.
  const [search] = useState(() => router.state.location.searchStr);
  // The code is exchanged once. Leaving the page takes it out of the address.
  const login = useQuery({
    queryKey: ['callback', search],
    queryFn: () => session.complete(new URLSearchParams(search)),
    enabled: !host.inFrame,
    staleTime: Infinity,
  });
  useEffect(() => {
    if (host.inFrame) host.tellParent({ callback: search });
  }, [host, search]);
  useEffect(() => {
    if (login.data) router.history.replace(login.data);
  }, [login.data, router]);
  return (
    <Screen>
      {login.error ? (
        <Problem
          text="The login could not be completed."
          action="Start again"
          onClick={() => void session.start('/')}
        />
      ) : (
        <Waiting />
      )}
    </Screen>
  );
}
