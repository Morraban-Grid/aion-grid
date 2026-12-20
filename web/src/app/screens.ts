// The screens of FR-042 and the spec that builds each one.
export const screens = [
  { path: '/', title: 'Overview', spec: '044' },
  { path: '/tasks', title: 'Tasks', spec: '045' },
  { path: '/queues', title: 'Queues', spec: '046' },
  { path: '/workers', title: 'Workers', spec: '046' },
  { path: '/dlq', title: 'DLQ', spec: '047' },
  { path: '/schedules', title: 'Cron schedules', spec: '048' },
  { path: '/users', title: 'Users', spec: '049' },
  { path: '/oauth-clients', title: 'OAuth2 clients', spec: '049' },
] as const;
