import {
  createRootRoute,
  createRoute,
  createRouter,
  type RouterHistory,
} from '@tanstack/react-router';

import { Layout } from './layout';
import { Failed, NotFound, Placeholder } from './pages';
import { screens } from './screens';

export { screens };

export function createAppRouter(history?: RouterHistory) {
  const root = createRootRoute({ component: Layout, notFoundComponent: NotFound });
  const routes = screens.map(({ path, title }) =>
    createRoute({
      getParentRoute: () => root,
      path,
      component: () => <Placeholder title={title} />,
    }),
  );
  return createRouter({
    routeTree: root.addChildren(routes),
    history,
    defaultErrorComponent: Failed,
  });
}

export type AppRouter = ReturnType<typeof createAppRouter>;
