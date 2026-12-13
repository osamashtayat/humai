/// <reference types="node" />
// Read with node:fs rather than `?raw`: Vite's dev-server file rules can deny a file outside frontend/.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { errorMessage, errorMessages } from './messages'

const protocolDoc = readFileSync(path.resolve(process.cwd(), '../docs/protocol.md'), 'utf8') // vitest runs in frontend/

/** Rows of the "Error codes" table: | `code` | text | sent as | */
function docTable(): Record<string, string> {
  const rows: Record<string, string> = {}
  for (const line of protocolDoc.split('\n')) {
    const m = /^\| `([a-z_]+\.[a-z_]+)` \| (.+?) \| .+\|$/.exec(line)
    if (m?.[1] && m[2]) rows[m[1]] = m[2]
  }
  return rows
}

describe('error messages', () => {
  it('match the table in docs/protocol.md exactly', () => {
    expect(errorMessages).toEqual(docTable())
  })

  it('never pass through an unknown code', () => {
    expect(errorMessage('something.new')).toBe(errorMessages['protocol.invalid'])
    expect(errorMessage('server.busy')).toBe(errorMessages['server.busy'])
  })
})
