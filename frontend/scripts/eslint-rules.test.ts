// @vitest-environment node
import { ESLint } from 'eslint';
import tseslint from 'typescript-eslint';
import { describe, expect, it } from 'vitest';
import { guards } from '../eslint.config.js';

// Lints in-memory snippets against the real guard blocks (globs included), without type information.
const eslint = new ESLint({
  cwd: process.cwd(),
  overrideConfigFile: true,
  overrideConfig: [{ files: ['**/*.{ts,tsx}'], languageOptions: { parser: tseslint.parser } }, ...guards],
});

async function ruleIds(code: string, filePath: string): Promise<string[]> {
  const [result] = await eslint.lintText(code, { filePath });
  return (result?.messages ?? []).map((m) => m.ruleId ?? m.message);
}

const openSocket = "export const s = new WebSocket('ws://x/ws');\n";
const importMocks = "import { handlers } from '../../mocks/handlers';\nexport const h = handlers;\n";

describe('lint guards', () => {
  it('rejects WebSocket outside src/shared/socket/', async () => {
    expect(await ruleIds(openSocket, 'src/features/chat/Chat.ts')).toEqual(['no-restricted-globals']);
    expect(await ruleIds("export const s = new window.WebSocket('ws://x/ws');\n", 'src/app/x.ts')).toEqual([
      'no-restricted-properties',
    ]);
  });

  it('allows WebSocket inside src/shared/socket/', async () => {
    expect(await ruleIds(openSocket, 'src/shared/socket/useGameSocket.ts')).toEqual([]);
  });

  it('rejects mock imports from production code', async () => {
    expect(await ruleIds(importMocks, 'src/features/game/useGame.ts')).toEqual(['no-restricted-imports']);
    expect(await ruleIds("import { ws } from 'msw';\nexport const w = ws;\n", 'src/app/App.tsx')).toEqual([
      'no-restricted-imports',
    ]);
  });

  it('allows mock imports in tests', async () => {
    expect(await ruleIds(importMocks, 'src/features/game/useGame.test.ts')).toEqual([]);
  });
});
