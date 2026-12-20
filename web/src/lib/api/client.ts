import createClient from 'openapi-fetch';

import type { paths } from './schema';

// The API is on the same origin (ADR-0139). The token of the person is added by spec 043.
export const api = createClient<paths>({ baseUrl: '/api/v1' });
