// @vitest-environment node
// The layer rules in eslint.config.js (docs/architecture.md, Frontend): each case lints one import as if it sat in
// the named file, and checks which rule message, if any, it gets.
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'

const eslint = new ESLint({ cwd: new URL('..', import.meta.url).pathname })

async function restricted(filePath: string, from: string): Promise<string[]> {
  const [result] = await eslint.lintText(`import { x } from '${from}'\nexport const y = x\n`, { filePath })
  if (!result) throw new Error(`no lint result for ${filePath}`)
  return result.messages.filter((m) => m.ruleId === 'no-restricted-imports').map((m) => /\b(shared-layer|feature-layer|feature-imports)\b/.exec(m.message)?.[1] ?? (m.message.includes('MSW') ? 'mocks' : m.message))
}

describe('frontend layer rules', () => {
  it.each([
    // [file, import, rule or '' when allowed]
    ['src/shared/ui/Thing.tsx', '../../features/game/useGame', 'shared-layer'],
    ['src/shared/socket/x.ts', '../../app/App', 'shared-layer'],
    ['src/shared/ui/Thing.tsx', '../protocol/types', ''],
    ['src/features/chat/x.tsx', '../../app/GamePage', 'feature-layer'],
    ['src/features/vote/x.tsx', '../chat/Timer', 'feature-imports'],
    ['src/features/vote/x.tsx', '../chat', ''],
    ['src/features/vote/x.tsx', '../game/gameReducer', ''],
    ['src/features/vote/x.tsx', '../../shared/ui/Notice', ''],
    ['src/features/vote/x.tsx', './VoteScreen', ''],
    ['src/features/vote/parts/x.tsx', '../../stats/useStats', 'feature-imports'],
    ['src/features/vote/parts/x.tsx', '../../game/useNow', ''],
    ['src/features/game/x.ts', '../chat', 'feature-imports'],
    ['src/features/game/x.ts', '../../shared/protocol/types', ''],
    ['src/app/x.tsx', '../features/chat', ''],
    ['src/features/chat/x.tsx', '../../mocks/node', 'mocks'],
  ])('%s importing %s', async (file, from, rule) => {
    expect(await restricted(file, from)).toEqual(rule ? [rule] : [])
  })
})
