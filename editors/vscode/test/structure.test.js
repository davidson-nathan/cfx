'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { structure, atPosition, renameTarget, valueFolds, valueKind } = require('../out/structure');
const { runCli, requireSuccess } = require('../out/cli');

test('structure tracks sections, array entries, assertions and quoted paths', () => {
  const lines = [
    '# comment', '[service]', 'port:int=8080', '"display.name" = "a#b"',
    '[[upstreams]]', 'host = "one"', '---', 'host = "two"',
    'description = """', 'not = "a key"', '"""'
  ];
  const entries = structure(lines);
  assert.deepEqual(entries.map(e => e.path), [
    ['service'], ['service', 'port'], ['service', 'display.name'],
    ['upstreams'], ['upstreams', 'host'], ['upstreams', 'host'], ['upstreams', 'description']
  ]);
  assert.equal(entries[1].type, 'int');
  assert.equal(entries[1].valueType, 'int');
  assert.notEqual(entries[4].scope, entries[5].scope);
  assert.equal(atPosition(entries, 2, 2), entries[1]);
  assert.equal(renameTarget(entries, entries[4]), true);
  assert.deepEqual(valueFolds(lines), [{ start: 8, end: 10 }]);
});

test('folds nested values and refuses ambiguous rename targets', () => {
  const lines = ['a = [', '  {', '    x = 1', '  }', ']', 'a = 2'];
  const entries = structure(lines);
  assert.equal(renameTarget(entries, entries[0]), false);
  assert.deepEqual(valueFolds(lines), [{ start: 1, end: 3 }, { start: 0, end: 4 }]);
  assert.equal(valueKind('1e3'), 'float');
});

test('CLI runner passes stdin and arguments without shell interpretation', async () => {
  const result = await runCli(process.execPath, ['-e',
    'process.stdin.pipe(process.stdout); process.stderr.write(process.argv[1])', 'a; b'], 'input');
  assert.equal(result.stdout, 'input');
  assert.equal(result.stderr, 'a; b');
  assert.equal(requireSuccess(result), 'input');
  await assert.rejects(runCli('cfx-command-that-does-not-exist', []), /Could not start/);
  const controller = new AbortController();
  const pending = runCli(process.execPath, ['-e', 'setTimeout(() => {}, 10000)'], '', controller.signal);
  controller.abort();
  await assert.rejects(pending, /cancelled/);
});

test('real CLI formatting, validation and edits', { skip: !process.env.CFX_TEST_CLI }, async () => {
  const cli = process.env.CFX_TEST_CLI;
  const fmt = await runCli(cli, ['fmt', '--mode', 'cfx', '-'], 'port=8080\n');
  assert.equal(requireSuccess(fmt), 'port = 8080\n');
  const validation = await runCli(cli, ['validate', '--mode', 'cfx', '--json', '-'], 'a=1\na=2\n');
  assert.equal(validation.code, 1);
  assert.equal(JSON.parse(validation.stdout).diagnostics[0].category, 'duplicate-key');
  const set = await runCli(cli, ['set', '--mode', 'cfx', '--', '-', 'port', '9090'], 'port = 8080\n');
  assert.equal(requireSuccess(set), 'port = 9090\n');
  const query = await runCli(cli, ['query', '--mode', 'cfx', '--', '{port: .port}', '-'], 'port = 8080\n');
  assert.match(requireSuccess(query), /port = 8080/);
});
