// End-to-end smoke test (OPS-03): the built SPA, served by `vite preview`, against the real Go server with
// AI_PROVIDER=fake. Two server instances keep the cases apart: one never picks an AI partner, so two browsers always
// pair with each other; the other always does, so a lone browser gets the scripted fake bot.
import { defineConfig, devices } from '@playwright/test'

const humanApi = 'http://127.0.0.1:8181'
const botApi = 'http://127.0.0.1:8182'

/** The game server, built from ../backend, on addr with the given AI target share. */
function gameServer(addr: string, share: string) {
  return {
    command: 'go run ./cmd/server',
    cwd: '../backend',
    url: `http://${addr}/healthz`,
    env: {
      HTTP_ADDR: addr,
      METRICS_ADDR: 'off',
      AI_PROVIDER: 'fake',
      AI_TARGET_SHARE: share,
      LOG_LEVEL: 'warn',
      // Browsers in one test share 127.0.0.1, and the matchmaker never pairs two players from one address. Each
      // browser context sends its own X-Forwarded-For, which the server believes from 127.0.0.1 (vite's proxy).
      TRUSTED_PROXIES: '127.0.0.1',
      SHUTDOWN_GRACE: '1s',
      // The bot types at a person's pace (BE-26); four times faster keeps each answer well inside the test's waits.
      BOT_TYPING_SPEED: '4',
      BOT_MIN_REPLY: '1s',
    },
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    stdout: 'pipe' as const,
  }
}

/** vite preview serving ../frontend/dist on port, proxying /ws and /api to api. Run `npm run build` there first. */
function spa(port: number, api: string) {
  return {
    command: `npx vite preview --port ${port} --strictPort --host 127.0.0.1 --bypass-lock`,
    cwd: '../frontend',
    url: `http://127.0.0.1:${port}/`,
    env: { HUMAI_BACKEND_URL: api },
    reuseExistingServer: !process.env.CI,
    timeout: 60_000,
  }
}

export default defineConfig({
  testDir: './tests',
  // A round can't be guessed before 45 s (D11), so a test takes about a minute; the projects run in parallel.
  timeout: 100_000,
  expect: { timeout: 15_000 },
  fullyParallel: true,
  workers: 3,
  retries: 0,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['list'], ['github']] : 'list',
  use: {
    ...devices['Desktop Chrome'],
    // Rerun a failing test with --trace on to see what happened.
    trace: 'off',
  },
  projects: [
    { name: 'human', testMatch: /human\.spec\.ts/, use: { baseURL: 'http://127.0.0.1:4181' } },
    { name: 'bot', testMatch: /(bot|resume)\.spec\.ts/, use: { baseURL: 'http://127.0.0.1:4182' } },
  ],
  webServer: [gameServer('127.0.0.1:8181', '0'), gameServer('127.0.0.1:8182', '1'), spa(4181, humanApi), spa(4182, botApi)],
})
