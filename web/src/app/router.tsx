import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  type RouterHistory,
} from '@tanstack/react-router';

import { Callback } from '@/routes/auth/callback';
import { Consent, Logout } from '@/routes/auth/challenge';
import { Login } from '@/routes/auth/login';

import { Guard } from './guard';
import { Failed, NotFound, Placeholder } from './pages';
import { screens } from './screens';

export { screens };

export function createAppRouter(history?: RouterHistory) {
  const root = createRootRoute({ component: Outlet });
  const page = <Path extends string>(path: Path, component: () => React.ReactNode) =>
    createRoute({ getParentRoute: () => root, path, component });
  // Every page under this one asks for a person who is logged in.
  const guarded = createRoute({ getParentRoute: () => root, id: 'guarded', component: Guard });
  const routes = screens.map(({ path, title }) =>
    createRoute({
      getParentRoute: () => guarded,
      path,
      component: () => <Placeholder title={title} />,
    }),
  );
  const unknown = createRoute({ getParentRoute: () => guarded, path: '$', component: NotFound });
  return createRouter({
    routeTree: root.addChildren([
      page('/auth/login', Login),
      page('/auth/consent', Consent),
      page('/auth/callback', Callback),
      page('/auth/logout', Logout),
      guarded.addChildren([...routes, unknown]),
    ]),
    history,
    defaultErrorComponent: Failed,
  });
}

export type AppRouter = ReturnType<typeof createAppRouter>;
