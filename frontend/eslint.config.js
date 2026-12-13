import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import globals from 'globals'
import tseslint from 'typescript-eslint'

const webSocketMessage = 'Only src/shared/socket/ talks to the server over WebSocket (plan §1.2). Use useGameSocket.'
const mswMessage = 'MSW belongs in src/mocks/ and tests only, so no mock code reaches production.'

// Layer rules (docs/architecture.md, Frontend). no-restricted-imports options replace each other between config
// objects, so every object below repeats the mock patterns.
const mockPatterns = [{ group: ['msw', 'msw/*'], message: mswMessage }, { group: ['**/mocks/*', '**/mocks'], message: mswMessage }]
/** @type {(...patterns: object[]) => import('eslint').Linter.RuleEntry} */
const restrictImports = (...patterns) => ['error', { patterns: [...mockPatterns, ...patterns] }]
const sharedLayer = {
  regex: '^(\\.\\./)+(features|app)(/|$)',
  message: 'shared-layer: src/shared/ never imports features/ or app/; move the code into shared/ or pass it in.',
}
const featureNoApp = {
  regex: '^(\\.\\./)+app(/|$)',
  message: 'feature-layer: features never import app/; app/ composes the features.',
}
/** @param {number} up how many `../` lead from the file to src/features/ */
const featureIndex = (up) => ({
  regex: `^${'\\.\\./'.repeat(up)}(?!game/)[a-z][^/]*/`,
  message: "feature-imports: use another feature only through its index (import { X } from '../stats'); only game/ may be imported by path. Export what you need from that feature's index.ts.",
})
const gameAlone = {
  regex: '^\\.\\./(?!game(/|$))[a-z][^/]*(/|$)',
  message: 'feature-imports: game/ never imports a phase feature; app/ composes them around the game state.',
}

export default tseslint.config(
  { ignores: ['dist', 'coverage', 'src/shared/protocol/types.ts'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ...tseslint.configs.strict],
    languageOptions: { ecmaVersion: 2023, globals: globals.browser },
    plugins: { 'react-hooks': reactHooks },
    rules: {
      ...reactHooks.configs.recommended.rules,
      'no-restricted-globals': ['error', { name: 'WebSocket', message: webSocketMessage }],
      'no-restricted-properties': [
        'error',
        { object: 'window', property: 'WebSocket', message: webSocketMessage },
        { object: 'globalThis', property: 'WebSocket', message: webSocketMessage },
        { object: 'self', property: 'WebSocket', message: webSocketMessage },
      ],
      'no-restricted-imports': restrictImports(),
    },
  },
  { files: ['src/shared/**/*.{ts,tsx}'], rules: { 'no-restricted-imports': restrictImports(sharedLayer) } },
  { files: ['src/features/*/*.{ts,tsx}'], rules: { 'no-restricted-imports': restrictImports(featureNoApp, featureIndex(1)) } },
  { files: ['src/features/*/*/**/*.{ts,tsx}'], rules: { 'no-restricted-imports': restrictImports(featureNoApp, featureIndex(2)) } },
  { files: ['src/features/game/**/*.{ts,tsx}'], rules: { 'no-restricted-imports': restrictImports(featureNoApp, gameAlone) } },
  {
    // The socket layer and the mock server are the only places allowed to touch WebSocket.
    files: ['src/shared/socket/**', 'src/mocks/**'],
    rules: { 'no-restricted-globals': 'off', 'no-restricted-properties': 'off' },
  },
  {
    // Mocks, tests and the dev-only bootstrap may import MSW and the mocks.
    files: ['src/mocks/**', 'src/test/**', '**/*.test.{ts,tsx}', 'src/main.tsx', 'vite.config.ts'],
    rules: { 'no-restricted-imports': 'off' },
  },
  {
    files: ['vite.config.ts', 'scripts/**/*.{js,mjs,ts}', 'eslint.config.js'],
    languageOptions: { globals: globals.node },
  },
  {
    files: ['scripts/**/*.mjs', 'eslint.config.js'],
    extends: [js.configs.recommended],
    languageOptions: { ecmaVersion: 2023, sourceType: 'module', globals: globals.node },
  },
)
