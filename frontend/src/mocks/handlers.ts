import { type MockTiming, type Scenario, gameHandler } from './game'

// Default handlers: the game socket with a chatty "human" partner at real timings. Dev picks another scenario with
// `?mock=<name>` (browser.ts); tests use gameHandler(scenario, fastTiming) through server.use().
export function createHandlers(scenario: Scenario = 'human', timing?: MockTiming) {
  return [gameHandler(scenario, timing)]
}

export const handlers = createHandlers()
