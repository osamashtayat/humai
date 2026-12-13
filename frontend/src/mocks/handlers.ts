import { ws } from 'msw';

/**
 * The game socket as MSW sees it. Shared by the dev server (src/main.tsx) and Vitest (src/test/setup.ts),
 * and never imported by production code (lint rule + `npm run check:dist`).
 * FE-01 adds the scripted partners (chatty human, quick bot, partner leaves…) once the protocol schema exists.
 */
export const gameSocket = ws.link('*/ws');

export const handlers = [
  gameSocket.addEventListener('connection', () => {
    // Accept the connection and stay quiet until FE-01 scripts the protocol.
  }),
];
