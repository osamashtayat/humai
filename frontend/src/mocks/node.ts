import { setupServer } from 'msw/node'
import { handlers } from './handlers'

// Vitest: started in src/test/setup.ts.
export const server = setupServer(...handlers)
