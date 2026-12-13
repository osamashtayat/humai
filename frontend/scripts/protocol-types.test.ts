// @vitest-environment node
import { execFile } from 'node:child_process'
import { copyFile, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { promisify } from 'node:util'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

const run = promisify(execFile)
const script = path.resolve(import.meta.dirname, 'protocol-types.mjs')
const fixture = path.resolve(import.meta.dirname, 'testdata/fixture.schema.json')

async function protocol(dir: string, ...args: string[]): Promise<{ code: number; output: string }> {
  const argv = [script, '--schema', path.join(dir, 'schema.json'), '--out', path.join(dir, 'types.ts'), ...args]
  try {
    const { stdout, stderr } = await run(process.execPath, argv, { cwd: dir })
    return { code: 0, output: stdout + stderr }
  } catch (error) {
    const e = error as { code: number; stdout: string; stderr: string }
    return { code: e.code, output: e.stdout + e.stderr }
  }
}

describe('protocol:types drift check', () => {
  let dir = ''
  beforeEach(async () => {
    dir = await mkdtemp(path.join(tmpdir(), 'humai-protocol-'))
  })
  afterEach(async () => {
    await rm(dir, { recursive: true, force: true })
  })

  it('skips while there is no schema', async () => {
    const result = await protocol(dir, '--check')
    expect(result.code).toBe(0)
    expect(result.output).toContain('skipping')
  })

  it('passes right after generating, fails once the schema changes', async () => {
    await copyFile(fixture, path.join(dir, 'schema.json'))
    expect((await protocol(dir)).code).toBe(0)
    const types = await readFile(path.join(dir, 'types.ts'), 'utf8')
    expect(types).toContain('Do not edit by hand')
    expect(types).toMatch(/state: 'start' \| 'stop'/)
    expect((await protocol(dir, '--check')).code).toBe(0)

    const schema = JSON.parse(await readFile(fixture, 'utf8'))
    schema.$defs.Typing.properties.state.enum.push('paused')
    await writeFile(path.join(dir, 'schema.json'), JSON.stringify(schema))
    const stale = await protocol(dir, '--check')
    expect(stale.code).toBe(1)
    expect(stale.output).toContain('stale')
  })

  it('keeps definitions no frame uses when the root is a oneOf (StatsResponse)', async () => {
    const schema = {
      $schema: 'https://json-schema.org/draft/2020-12/schema',
      title: 'Protocol',
      $defs: {
        Ping: { type: 'object', properties: { type: { const: 'ping' } }, required: ['type'], additionalProperties: false },
        Body: { title: 'Body', type: 'object', properties: { n: { type: 'integer' } }, required: ['n'], additionalProperties: false },
      },
      oneOf: [{ $ref: '#/$defs/Ping' }],
    }
    await writeFile(path.join(dir, 'schema.json'), JSON.stringify(schema))
    expect((await protocol(dir)).code).toBe(0)
    const types = await readFile(path.join(dir, 'types.ts'), 'utf8')
    expect(types).toMatch(/export type Protocol = Ping/)
    expect(types).toMatch(/export interface Body \{\n {2}n: number\n\}/)
    expect(types).not.toContain('ProtocolDefinitions')
  })

  it('fails when types exist without a schema', async () => {
    await writeFile(path.join(dir, 'types.ts'), '// leftover\n')
    expect((await protocol(dir, '--check')).code).toBe(1)
  })
})
