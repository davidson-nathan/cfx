'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { PassThrough } = require('node:stream');
const { executableError, operationGuidance, readCliJson } = require('../out/error-guidance');
const { validateText, isParserDiagnostic } = require('../out/validation');
const { formatText } = require('../out/format');
const { requireSuccess } = require('../out/cli');

function childProcess() {
  const child = new EventEmitter();
  child.stdin = new PassThrough();
  child.stdout = new PassThrough();
  child.stderr = new PassThrough();
  child.kill = () => { child.killed = true; return true; };
  return child;
}

test('process and operation failures include specific recovery steps', () => {
  assert.match(executableError(Object.assign(new Error('missing'), { code: 'ENOENT' })), /not found.*cfx.executable/);
  assert.match(executableError(Object.assign(new Error('denied'), { code: 'EACCES' })), /permissions/);
  assert.match(operationGuidance('merge', 'conflict'), /Last value wins/);
  assert.throws(() => requireSuccess({ code: 1, stderr: 'bad query', stdout: '' }, 'query'),
    /bad query[\s\S]*query expression/);
  assert.throws(() => readCliJson('{', 'comparison'), /invalid response during comparison[\s\S]*Check CLI/);
});

test('malformed CLI diagnostics are rejected and positionless failures retain guidance', async () => {
  assert.equal(isParserDiagnostic({ message: 'bad', position: { line: 0, column: 1 } }), false);
  const malformed = childProcess();
  const job = validateText('cfx', '', { spawnProcess: () => malformed });
  malformed.stdout.write(JSON.stringify({ valid: false, diagnostics: [{ message: 5 }] }));
  malformed.emit('close', 1);
  assert.equal((await job.promise).kind, 'failed');

  const noPosition = childProcess();
  const other = validateText('cfx', '', { spawnProcess: () => noPosition });
  noPosition.stdout.write(JSON.stringify({ valid: false, diagnostics: [
    { category: 'io-failure', message: 'read failed' }
  ] }));
  noPosition.emit('close', 1);
  assert.match((await other.promise).message, /read failed[\s\S]*permissions|read failed[\s\S]*read or write/);
});

test('formatter reports the CLI reason once and suppresses cancellation warnings', async () => {
  const child = childProcess(), failures = [];
  const job = formatText('cfx', 'a = [', { spawnProcess: () => child, onFailure: m => failures.push(m) });
  child.stderr.write('expected closing bracket');
  child.emit('close', 2);
  assert.equal(await job.promise, null);
  assert.equal(failures.length, 1);
  assert.match(failures[0], /expected closing bracket[\s\S]*Validate Document/);

  const cancelled = childProcess();
  const pending = formatText('cfx', '', { spawnProcess: () => cancelled, onFailure: m => failures.push(m) });
  pending.cancel();
  cancelled.emit('close', null);
  assert.equal(await pending.promise, null);
  assert.equal(failures.length, 1);
});
