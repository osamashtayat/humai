import { setupServer } from 'msw/node';
import { handlers } from './handlers';

/** MSW for Vitest: intercepts WebSocket (and fetch) in the test process. */
export const server = setupServer(...handlers);
