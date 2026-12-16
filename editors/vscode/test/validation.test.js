'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { PassThrough } = require('node:stream');
const { validateText } = require('../validation');

function fakeProcess() {
  const child = new EventEmitter();
  child.stdin = new PassThrough();
  child.stderr = new PassThrough();
  child.kill = signal => { child.killed = true; child.signal = signal; return true; };
  return child;
}

test('validates the supplied unsaved text and distinguishes parser and process failures', async () => {
  for (const [code, stderr, kind] of [
    [0, '', 'valid'], [1, 'cfxq: 2:1: duplicate assignment key "a"\n', 'invalid'],
    [1, 'cfxq: input error: broken pipe', 'failed'], [2, '', 'failed']
  ]) {
    const child = fakeProcess();
    let input = '';
    child.stdin.on('data', chunk => { input += chunk; });
    const job = validateText('/custom/cfxq', 'unsaved = 1', { spawnProcess(command, args) {
      assert.equal(command, '/custom/cfxq');
      assert.deepEqual(args, ['--mode', 'cfx', 'empty', '-']);
      return child;
    } });
    child.stderr.write(stderr);
    child.emit('close', code);
    assert.equal((await job.promise).kind, kind);
    assert.equal(input, 'unsaved = 1');
  }
});

test('missing executable, cancellation and timeout are distinct', async () => {
  const missing = fakeProcess();
  const unavailable = validateText('missing', '', { spawnProcess: () => missing });
  missing.emit('error', Object.assign(new Error('missing'), { code: 'ENOENT' }));
  assert.equal((await unavailable.promise).kind, 'unavailable');
  const child = fakeProcess();
  const cancelled = validateText('old', '', { spawnProcess: () => child });
  cancelled.cancel();
  child.emit('close', 1);
  assert.equal((await cancelled.promise).kind, 'cancelled');
  assert.equal(child.signal, 'SIGKILL');
  const slow = fakeProcess();
  const timeout = validateText('slow', '', { timeout: 10, spawnProcess: () => slow });
  assert.equal((await timeout.promise).kind, 'timeout');
  assert.equal(slow.signal, 'SIGKILL');
});
