import { setupServer } from 'msw/node'

// Vitest: started in src/test/setup.ts with no handlers. Each test adds the game scenario it needs
// (server.use(gameHandler(scenario, fastTiming))), so two scripted servers never answer the same socket.
export const server = setupServer()
