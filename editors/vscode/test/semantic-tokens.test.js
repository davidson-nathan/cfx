'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { cfxTokens } = require('../out/semantic-tokens');
const { cfxTypeHints } = require('../out/inlay-hints');

function classified(source) {
  const lines = source.split('\n');
  return cfxTokens(source).map(t => [lines[t.line].slice(t.start, t.start + t.length), t.type, t.declaration]);
}

test('classifies declarations, assertions, nested keys and scalar values', () => {
  const source = '[server]\nport:int = 8080\nname = "hello"\nsettings = { enabled = true, count = -3, ratio = 1.5 }\n';
  assert.deepEqual(classified(source), [
    ['server', 'namespace', true], ['port', 'property', true], ['int', 'type', false],
    ['8080', 'number', false], ['name', 'property', true], ['"hello"', 'string', false],
    ['settings', 'property', true], ['enabled', 'property', true], ['true', 'boolean', false],
    ['count', 'property', true], ['-3', 'number', false], ['ratio', 'property', true], ['1.5', 'number', false]
  ]);
  assert.deepEqual(cfxTypeHints(source).map(h => h.label), [': string', ': table', ': bool', ': int', ': float']);
});

test('skips comments and handles multiline strings without classifying their contents as keys', () => {
  const source = 'text = """first\nfake = true\nlast"""\n/* x = 1\nx = 2 */\nreal = null # ignored = 3';
  const tokens = classified(source);
  assert(tokens.some(([text, type]) => text === 'fake = true' && type === 'string'));
  assert(!tokens.some(([text, type]) => text === 'fake' && type === 'property'));
  assert(!tokens.some(([text]) => text === 'ignored'));
  assert.deepEqual(cfxTypeHints(source).map(h => h.label), [': string', ': null']);
});

test('does not offer redundant hints for explicit assertions', () => {
  assert.deepEqual(cfxTypeHints('a:int = 1\nb = [1, 2]\n"quoted key" = false').map(h => h.label), [': array', ': bool']);
  assert.deepEqual(cfxTokens('x'.repeat(1_000_001)), []);
});
