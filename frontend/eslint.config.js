import js from '@eslint/js';
import reactHooks from 'eslint-plugin-react-hooks';
import reactRefresh from 'eslint-plugin-react-refresh';
import { defineConfig, globalIgnores } from 'eslint/config';
import globals from 'globals';
import tseslint from 'typescript-eslint';

const webSocketMessage =
  'Only src/shared/socket/ may use WebSocket (plan §1.2). Use the game socket hook instead.';
const mockImportMessage = 'MSW and src/mocks are for dev and tests only; production code must not import them.';

/** The project's own guards, exported so scripts/eslint-rules.test.ts can check them. */
/** @type {import('eslint').Linter.Config[]} */
export const guards = [
  {
    // The one rule that keeps the socket in one place: no WebSocket anywhere in src/ except src/shared/socket/.
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['src/shared/socket/**'],
    rules: {
      'no-restricted-globals': ['error', { name: 'WebSocket', message: webSocketMessage }],
      'no-restricted-properties': [
        'error',
        { object: 'window', property: 'WebSocket', message: webSocketMessage },
        { object: 'globalThis', property: 'WebSocket', message: webSocketMessage },
        { object: 'self', property: 'WebSocket', message: webSocketMessage },
      ],
    },
  },
  {
    // Mock code stays out of production: only mocks, tests and the DEV-guarded bootstrap may import it.
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['src/mocks/**', 'src/test/**', 'src/**/*.test.{ts,tsx}', 'src/main.tsx'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            { group: ['msw', 'msw/*', 'virtual:msw'], message: mockImportMessage },
            { group: ['**/mocks', '**/mocks/*'], message: mockImportMessage },
          ],
        },
      ],
    },
  },
];

export default defineConfig([
  globalIgnores(['dist', 'coverage', 'src/shared/protocol/types.ts']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.strictTypeChecked,
      reactHooks.configs.flat['recommended-latest'],
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      globals: globals.browser,
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    rules: {
      '@typescript-eslint/no-confusing-void-expression': ['error', { ignoreArrowShorthand: true }],
    },
  },
  {
    files: ['**/*.{js,mjs}'],
    extends: [js.configs.recommended],
    languageOptions: { globals: globals.node },
  },
  ...guards,
]);
