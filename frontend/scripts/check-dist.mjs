// Runs after `vite build`. Fails when the production bundle contains mock code (MSW) or a reference to another origin
// (fonts, analytics, CDNs): the app makes no third-party requests (backlog FE-00).
import { readdir, readFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const dist = path.resolve(path.dirname(fileURLToPath(import.meta.url)), process.argv[2] ?? '../dist')

// Strings that only exist in MSW or our mocks.
const MOCK_MARKERS = ['mockServiceWorker', 'msw', 'setupWorker', 'ws.link(']

// Absolute URLs that are text inside libraries, never fetched: React's error-decoder link and XML namespaces.
const ALLOWED_URL_PREFIXES = ['https://react.dev/errors/', 'http://www.w3.org/', 'https://www.w3.org/']

const URL_PATTERN = /\b(?:https?|wss?):\/\/[^\s"'`)<>\\]+/g

/** @param {string} dir @returns {Promise<string[]>} */
async function files(dir) {
  const entries = await readdir(dir, { withFileTypes: true })
  const nested = await Promise.all(
    entries.map((e) => (e.isDirectory() ? files(path.join(dir, e.name)) : Promise.resolve([path.join(dir, e.name)]))),
  )
  return nested.flat()
}

const problems = []
for (const file of await files(dist)) {
  const name = path.relative(dist, file)
  if (/mockServiceWorker/i.test(name)) problems.push(`${name}: MSW worker script in the build`)
  if (!/\.(?:html|css|js|mjs|json|svg|webmanifest|txt)$/.test(file)) continue

  const text = await readFile(file, 'utf8')
  for (const marker of MOCK_MARKERS) {
    const re = marker === 'msw' ? /\bmsw\b/ : new RegExp(marker.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    if (re.test(text)) problems.push(`${name}: mock code ("${marker}")`)
  }
  for (const [url] of text.matchAll(URL_PATTERN)) {
    if (!ALLOWED_URL_PREFIXES.some((p) => url.startsWith(p))) problems.push(`${name}: third-party URL ${url}`)
  }
}

if (problems.length > 0) {
  console.error(`check-dist: ${problems.length} problem(s) in ${path.relative(process.cwd(), dist)}:`)
  for (const p of [...new Set(problems)]) console.error(`  - ${p}`)
  process.exitCode = 1
} else {
  console.log('check-dist: no mock code and no third-party URLs in the build.')
}
