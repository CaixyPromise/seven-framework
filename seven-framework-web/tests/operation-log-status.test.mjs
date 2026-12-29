import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/lib/operationLogStatus.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 },
});
const { getOperationLogStatus } = await import(
  `data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`
);

test('operation logs distinguish pending and missing outcomes from failures', () => {
  assert.deepEqual(getOperationLogStatus(2), { status: 'warning', text: '结果待确认' });
  assert.deepEqual(getOperationLogStatus(1), { status: 'success', text: '成功' });
  assert.deepEqual(getOperationLogStatus(0), { status: 'error', text: '失败' });
  assert.deepEqual(getOperationLogStatus(undefined), { status: 'default', text: '未知' });
});
