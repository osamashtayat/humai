// Runs after `vite build`. Fails when the production bundle contains mock code (MSW) or a reference to another origin
// (fonts, analytics, CDNs): the app makes no third-party requests (backlog FE-00). Also enforces the size budget (FE-08).
import { readdir, readFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'

// Size budget (FE-08), in bytes: JS and CSS gzipped as served, fonts as the woff2 files a browser downloads.
// The Sentry chunk (OPS-12) has its own budget: it is loaded after the game, and only when the server has error
// tracking on, so it never delays the first screen.
const BUDGET = { js: 100 * 1024, css: 15 * 1024, woff2: 160 * 1024, monitoringJs: 64 * 1024 }
const MONITORING_CHUNK = /^assets\/sentry-[\w-]+\.js$/

const dist = path.resolve(path.dirname(fileURLToPath(import.meta.url)), process.argv[2] ?? '../dist')

// Strings that only exist in MSW or our mocks.
const MOCK_MARKERS = ['mockServiceWorker', 'msw', 'setupWorker', 'ws.link(']

// Absolute URLs that are text inside libraries, never fetched: React's error-decoder link, XML namespaces, and a docs
// link in a Sentry console warning.
const ALLOWED_URL_PREFIXES = [
  'https://react.dev/errors/',
  'http://www.w3.org/',
  'https://www.w3.org/',
  'https://docs.sentry.io/',
  // FE-11: the site's own canonical and share-image URLs, the JSON-LD vocabulary and the sitemap namespace.
  'https://playhumai.com/',
  'https://schema.org',
  'http://www.sitemaps.org/schemas/sitemap/',
]

// FE-11: files scripts/seo.ts writes; Caddy serves /terms and /privacy from the .html files.
const REQUIRED_FILES = ['index.html', 'terms.html', 'privacy.html', 'robots.txt', 'sitemap.xml', 'og.png', 'favicon.svg']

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
/** @type {Record<string, number>} */
const sizes = { js: 0, css: 0, woff2: 0, monitoringJs: 0 }
for (const file of await files(dist)) {
  const name = path.relative(dist, file)
  const ext = path.extname(file).slice(1)
  const kind = ext === 'js' && MONITORING_CHUNK.test(name.split(path.sep).join('/')) ? 'monitoringJs' : ext
  if (ext === 'js' || ext === 'css') sizes[kind] = (sizes[kind] ?? 0) + gzipSync(await readFile(file)).length
  if (ext === 'woff2') sizes.woff2 = (sizes.woff2 ?? 0) + (await readFile(file)).length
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

const built = new Set((await files(dist)).map((f) => path.relative(dist, f).split(path.sep).join('/')))
for (const file of REQUIRED_FILES) {
  if (!built.has(file)) problems.push(`${file} is missing (scripts/seo.ts)`)
}
for (const file of ['index.html', 'terms.html', 'privacy.html']) {
  if (built.has(file) && (await readFile(path.join(dist, file), 'utf8')).includes('<!--seo-')) {
    problems.push(`${file}: an unfilled <!--seo-…--> placeholder`)
  }
}

for (const [kind, limit] of Object.entries(BUDGET)) {
  const size = sizes[kind] ?? 0
  if (size > limit) problems.push(`${kind} is ${kb(size)}, over the ${kb(limit)} budget`)
}

/** @param {number} n */
function kb(n) {
  return `${(n / 1024).toFixed(1)} KB`
}

if (problems.length > 0) {
  console.error(`check-dist: ${problems.length} problem(s) in ${path.relative(process.cwd(), dist)}:`)
  for (const p of [...new Set(problems)]) console.error(`  - ${p}`)
  process.exitCode = 1
} else {
  console.log('check-dist: no mock code and no third-party URLs in the build.')
  console.log(
    `check-dist: within budget (js ${kb(sizes.js ?? 0)} gz, css ${kb(sizes.css ?? 0)} gz, fonts ${kb(sizes.woff2 ?? 0)} woff2, ` +
      `Sentry chunk ${kb(sizes.monitoringJs ?? 0)} gz).`,
  )
}
