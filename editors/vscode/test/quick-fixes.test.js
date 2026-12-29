'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { quickFixes } = require('../out/quick-fixes');

function apply(source, line, column, category, message) {
  return quickFixes(source, line, column, category, message).map(fix => ({
    title: fix.title,
    text: source.slice(0, fix.start) + fix.replacement + source.slice(fix.end)
  }));
}

test('repairs scalar assertions and offers removal', () => {
  assert.deepEqual(apply('port:int = "bad"\n', 0, 5, 'type-assertion-mismatch', 'type assertion'), [
    { title: 'Change assertion to string', text: 'port:string = "bad"\n' },
    { title: 'Remove type assertion', text: 'port = "bad"\n' }
  ]);
  assert.equal(apply('x:integer = 42', 0, 2, 'unknown-type-assertion', 'unknown type assertion')[0].text, 'x:int = 42');
  assert.equal(apply('"a:b":int = true', 0, 6, 'type-assertion-mismatch', 'type assertion')[0].text, '"a:b":bool = true');
});

test('repairs missing separators and section closers', () => {
  assert.equal(apply('port 8080\n', 0, 5, 'unexpected-token', "expected '=' after assignment path")[0].text, 'port = 8080\n');
  assert.equal(apply('[service # note\n', 0, 9, 'unexpected-token', "expected ']' to close section")[0].text, '[service] # note\n');
  assert.equal(apply('[[servers\n', 0, 9, 'unexpected-token', "expected ']]' to close array section")[0].text, '[[servers]]\n');
});

test('repairs simple strings and offers values for empty assignments', () => {
  assert.equal(apply('name = "hello\n', 0, 13, 'invalid-string', 'line ending in basic string')[0].text, 'name = "hello"\n');
  assert.deepEqual(apply('port =\n', 0, 6, 'unexpected-token', 'expected a value').map(x => x.text),
    ['port = true\n', 'port = false\n', 'port = 0\n', 'port = ""\n', 'port = null\n']);
});

test('removes only standalone duplicate scalar assignments', () => {
  assert.equal(apply('a=1\r\na=2\r\n', 1, 0, 'duplicate-key', 'duplicate assignment')[0].text, 'a=1\r\n');
  for (const source of ['a=1\na=2 # note\n', 'a=1\na=[1,2]\n', 'a=1\na={x=2}\n']) {
    assert.deepEqual(apply(source, 1, 0, 'duplicate-key', 'duplicate assignment'), []);
  }
});

test('avoids guesses in comments, multiline strings, and complex values', () => {
  assert.deepEqual(apply('x = """\na=2\n"""', 1, 0, 'duplicate-key', 'duplicate assignment'), []);
  assert.deepEqual(apply('/*\na=2\n*/', 1, 0, 'duplicate-key', 'duplicate assignment'), []);
  assert.deepEqual(apply('x:int = [1,2]', 0, 2, 'type-assertion-mismatch', 'type assertion').map(x => x.title), ['Remove type assertion']);
  assert.deepEqual(apply('x = "hello\\\n', 0, 10, 'invalid-string', 'line ending in basic string'), []);
  assert.deepEqual(apply('port 8080', 0, 5, 'other', 'expected a value'), []);
});

test('suggested corrections validate against the real CLI', { skip: !process.env.CFX_TEST_CLI }, () => {
  const { spawnSync } = require('node:child_process');
  const { diagnosticOffsets } = require('../out/editing');
  const validate = text => {
    const run = spawnSync(process.env.CFX_TEST_CLI, ['validate', '--mode', 'cfx', '--json', '-'], { input: text, encoding: 'utf8' });
    if (run.error) throw run.error;
    return JSON.parse(run.stdout);
  };
  for (const source of [
    'port 8080\n', 'port:integer = 42\n', '[service\nport = 1\n',
    '[[servers\nport = 1\n', 'name = "hello\n', 'a = 1\na = 2\n',
    'port:int = "bad"\n', 'port = # comment\n'
  ]) {
    const result = validate(source);
    assert.equal(result.valid, false, source);
    const issue = result.diagnostics[0];
    const line = source.split('\n')[issue.position.line - 1];
    const [column] = diagnosticOffsets(line, issue.position.column, issue.position.line === 1);
    const fixes = quickFixes(source, issue.position.line - 1, column, issue.category, issue.message);
    assert(fixes.length, JSON.stringify(issue));
    for (const fix of fixes) {
      const candidate = source.slice(0, fix.start) + fix.replacement + source.slice(fix.end);
      assert.equal(validate(candidate).valid, true, candidate);
    }
  }
});
