import { useRouterState } from '@tanstack/react-router';
import { useEffect } from 'react';

import { useAuth } from '@/lib/auth/context';
import { Screen, Waiting } from '@/routes/auth/screen';

import { Layout } from './layout';

export function Guard() {
  const { session } = useAuth();
  const address = useRouterState({ select: (state) => state.location.href });
  const loggedIn = session.token() !== null;
  useEffect(() => {
    if (!loggedIn) void session.start(address);
  }, [loggedIn, address, session]);
  if (!loggedIn) {
    return (
      <Screen>
        <Waiting />
      </Screen>
    );
  }
  return <Layout />;
}
