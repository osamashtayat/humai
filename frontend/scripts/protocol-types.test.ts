// @vitest-environment node
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { protocolTypes } from './protocol-types.mjs';

const schema = {
  title: 'ServerEvent',
  type: 'object',
  required: ['type'],
  properties: { type: { const: 'timer_sync' } },
};

describe('protocol:types', () => {
  let dir: string;
  let schemaPath: string;
  let typesPath: string;

  beforeEach(async () => {
    dir = await mkdtemp(join(tmpdir(), 'humai-protocol-'));
    schemaPath = join(dir, 'protocol.schema.json');
    typesPath = join(dir, 'types.ts');
  });
  afterEach(() => rm(dir, { recursive: true, force: true }));

  it('passes without a schema or types (before BE-01)', async () => {
    expect((await protocolTypes({ schemaPath, typesPath, check: true })).ok).toBe(true);
  });

  it('fails when types exist without a schema', async () => {
    await writeFile(typesPath, 'export {};\n');
    expect((await protocolTypes({ schemaPath, typesPath, check: true })).ok).toBe(false);
  });

  it('generates types that the check then accepts', async () => {
    await writeFile(schemaPath, JSON.stringify(schema));
    expect((await protocolTypes({ schemaPath, typesPath, check: true })).ok).toBe(false); // missing

    expect((await protocolTypes({ schemaPath, typesPath })).ok).toBe(true);
    expect(await readFile(typesPath, 'utf8')).toContain('export interface ServerEvent');
    expect((await protocolTypes({ schemaPath, typesPath, check: true })).ok).toBe(true);
  });

  it('fails the drift check when the schema changes after generation', async () => {
    await writeFile(schemaPath, JSON.stringify(schema));
    await protocolTypes({ schemaPath, typesPath });

    const changed = { ...schema, properties: { ...schema.properties, seq: { type: 'integer' } } };
    await writeFile(schemaPath, JSON.stringify(changed));

    const result = await protocolTypes({ schemaPath, typesPath, check: true });
    expect(result.ok).toBe(false);
    expect(result.message).toContain('stale');
  });
});
