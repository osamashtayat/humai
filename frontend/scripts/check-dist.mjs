// Run after `npm run build`: fails if mock code or the MSW worker reached the production build, or if the built
// page references another origin (the app makes no third-party requests).
import { readdir, readFile } from 'node:fs/promises';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const dist = resolve(dirname(fileURLToPath(import.meta.url)), '../dist');

const forbiddenFiles = [/mockServiceWorker\.js$/];
// Strings that only exist in MSW or in src/mocks.
const forbiddenText = [/mockServiceWorker/, /\bmsw\b/i, /gameSocket/, /setupWorker|setupServer/];
// Loading anything from another origin: <script src>, <link href>, CSS url(), @import.
const externalReference = /(?:src|href)\s*=\s*["']?(?:https?:)?\/\/|url\(\s*["']?(?:https?:)?\/\/|@import\s+["']?(?:https?:)?\/\//i;

/** @param {string} dir @returns {Promise<string[]>} */
async function walk(dir) {
  const entries = await readdir(dir, { withFileTypes: true });
  const nested = await Promise.all(
    entries.map((entry) => (entry.isDirectory() ? walk(join(dir, entry.name)) : [join(dir, entry.name)])),
  );
  return nested.flat();
}

let files;
try {
  files = await walk(dist);
} catch {
  console.error('check:dist: no dist/ folder; run `npm run build` first');
  process.exit(1);
}

const problems = [];
for (const file of files) {
  const name = relative(dist, file);
  if (forbiddenFiles.some((pattern) => pattern.test(name))) problems.push(`${name}: MSW worker in the build`);
  if (!/\.(js|css|html)$/.test(name)) continue;
  const text = await readFile(file, 'utf8');
  for (const pattern of forbiddenText) {
    if (pattern.test(text)) problems.push(`${name}: contains ${pattern} (mock code)`);
  }
  if (/\.(css|html)$/.test(name) && externalReference.test(text)) {
    problems.push(`${name}: references another origin`);
  }
}

if (problems.length > 0) {
  console.error(`check:dist: ${problems.length} problem(s)\n  ${problems.join('\n  ')}`);
  process.exit(1);
}
console.log(`check:dist: ${files.length} files, no mock code, no third-party references`);
