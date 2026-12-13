import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import globals from 'globals'
import tseslint from 'typescript-eslint'

const webSocketMessage = 'Only src/shared/socket/ talks to the server over WebSocket (plan §1.2). Use useGameSocket.'
const mswMessage = 'MSW belongs in src/mocks/ and tests only, so no mock code reaches production.'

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
      'no-restricted-imports': [
        'error',
        { patterns: [{ group: ['msw', 'msw/*'], message: mswMessage }, { group: ['**/mocks/*', '**/mocks'], message: mswMessage }] },
      ],
    },
  },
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
