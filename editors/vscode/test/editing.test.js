'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const path = require('node:path');
const { analyze, parsePath, displayPath, formatText, formatEdits, diagnosticOffsets } = require('../editing');
const { completions } = require('../completions');
const { historyKey, mergeHistory } = require('../history');

function suggest(source, line, character = source.split('\n')[line].length, history) {
  return completions(source.split('\n'), { line, character }, history);
}
const labels = items => items.map(item => item.label);

test('paths decode quoted components, escapes and literal dots', () => {
  assert.deepEqual(parsePath('"a.b" . "na\\u006de"'), ['a.b', 'name']);
  assert.deepEqual(parsePath('"\\U0001F600".key'), ['😀', 'key']);
  assert.equal(displayPath(['a.b', 'name']), '"a.b".name');
  for (const invalid of ['a.', '""', '"unterminated', '9key', 'a = b']) assert.equal(parsePath(invalid), null);
});

test('scope tracks nested sections and separate array entries', () => {
  const source = '[[services]]\nname = "one"\n[services.details]\nsku = "A"\n---\nport = 80\n\n[[services]]\nhost = "x"';
  const first = suggest(source.replace('name =', '\nname ='), 1, 0);
  assert(!labels(first).includes('name')); // Later occurrences in the same entry are considered.
  const second = labels(suggest(source, 6));
  assert(second.includes('name'));
  assert(!second.includes('port'));
  const nested = labels(suggest(source + '\n[services.details]\n', 10, 0));
  assert(nested.includes('sku')); // The separator is outside the nested section.
  assert.equal(analyze(source.split('\n'), { line: 3, character: 0 }).context.section, 'services.details');
});

test('completion replaces partial keys, assertions and values', () => {
  let items = suggest('[svc]\nport:int = 80\npoZZ = 1', 2, 2);
  assert(labels(items).includes('port')); // Explicit typing can reuse an assigned key.
  items = suggest('[svc]\nportZZ = 80', 1, 2);
  const port = items.find(x => x.label === 'port');
  assert.deepEqual([port.start, port.end], [0, 6]);
  items = suggest('port:inZZ = 1', 0, 7);
  assert.deepEqual(items.find(x => x.label === 'int'), {
    label: 'int', kind: 'TypeParameter', detail: 'CFX type assertion', start: 5, end: 9,
    snippet: undefined, sortText: undefined
  });
  items = suggest('enabled:bool = trZZ', 0, 18);
  assert.deepEqual(labels(items), ['true', 'false']);
  assert.deepEqual([items[0].start, items[0].end], [15, 19]);
  items = suggest('enabled:bool =  true', 0, 15);
  const enabled = items.find(x => x.label === 'true');
  assert.deepEqual([enabled.start, enabled.end], [15, 20]);
  assert(labels(suggest('[service]\n["other"]\n[ser', 2)).includes('service'));
});

test('quoted keys, comments, multiline bodies and document strings', () => {
  const source = '\uFEFF[one]\r\n"a.b" = "first"\r\n[two]\r\n"a.b" = "second"\r\n"a.b" = ';
  const values = labels(suggest(source, 4));
  assert(values.includes('"second"'));
  assert(values.includes('"first"'));
  for (const [text, line, col] of [
    ['# comment', 0, 5],
    ['x = """\nbody text\n"""', 1, 4], ['/* comment\nmore */', 1, 3]
  ]) assert.deepEqual(suggest(text, line, col), []);
  assert(labels(suggest('[["a.b"]]\n"na\\u006de" = "x"\n---\nna', 3)).includes('name'));
  assert(labels(suggest('name = 1\n"na', 1)).includes('"na') === false);
});

test('suggests document keys and old strings across sections and array entries', () => {
  const source = 'a = 2\nz = 1\n[[products]]\nprice = 10\nname = "Hammer"\n---\n' +
    'name = "Nail"\nprice = 5\n[alpha]\nvalue = "first"\n[zeta]\nvalue = "last"\nva';
  const key = suggest(source, 12).find(x => x.label === 'value');
  assert.deepEqual([key.start, key.end], [0, 2]);
  const input = source + ' = "las"';
  const value = suggest(input, 12, 8).find(x => x.label === '"last"');
  assert.deepEqual([value.start, value.end], [5, 10]);
  assert(labels(suggest(input, 12, 10)).includes('"last"'));
  assert(labels(suggest(source + ' = "Ham', 12)).includes('"Hammer"'));
  assert(!labels(suggest('x:bool = "las"', 0, 13)).includes('"last"'));
  assert.deepEqual(suggest('# "las"', 0, 6), []);
});

test('matches quoted and dotted paths, including escaped section names', () => {
  const source = '["a]b"]\n"parent".\"child.key\" = 1\n["a';
  const section = suggest(source, 2).find(x => x.label === '"a]b"');
  assert(section);
  assert.deepEqual([section.start, section.end], [1, 3]);
  const dotted = suggest('parent."child.key" = 1\nparent."chi', 1).find(x => x.label === 'parent."child.key"');
  assert(dotted);
  assert.deepEqual([dotted.start, dotted.end], [0, 11]);
  assert(labels(suggest('["a=b"]\nx = 1\n["a=', 2)).includes('"a=b"'));
  assert.deepEqual(parsePath('"\\U0001F600"."\\\\U00000041"'), ['😀', '\\U00000041']);
});

test('matches equivalent string escapes and Unicode without breaking replacement ranges', () => {
  const source = 'name = "éclair"\nother = "a\\\"b"\nname = "\\u00e9cl"';
  const item = suggest(source, 2, source.split('\n')[2].length - 1).find(x => x.label === '"éclair"');
  assert(item);
  assert.deepEqual([item.start, item.end], [7, 17]);
  assert(item.filterText.includes('\\u00e9cl'));
  assert(labels(suggest(source + '\nx = "a\\\"', 3)).includes('"a\\\"b"'));
  assert(labels(suggest('x = "\\U0001F600ok"\ny = "😀', 1)).includes('"\\U0001F600ok"'));
});

test('only suggests values accepted by the asserted type', () => {
  const source = 'a = 42\nb = 1.5\nc = 9007199254740993\nd = "text"\ne = true\nx:float = ';
  const floats = labels(suggest(source, 5));
  assert(floats.includes('42'));
  assert(floats.includes('1.5'));
  assert(!floats.includes('9007199254740993'));
  assert(!floats.includes('"text"'));
  assert(!floats.includes('true'));
  const ints = labels(suggest(source.replace('x:float', 'x:int'), 5));
  assert(ints.includes('9007199254740993'));
  assert(!ints.includes('1.5'));
  const bools = labels(suggest(source.replace('x:float', 'x:bool'), 5));
  assert.deepEqual(bools, ['true', 'false']);
});

test('history is bounded, names only, and isolated by workspace root', () => {
  const fields = new Map(Array.from({ length: 300 }, (_, i) => ['s' + i, new Set(['a', 'b'])]));
  const history = mergeHistory([['bad = secret', ['value']], ['', ['x = "secret"', 'ok']]], fields);
  assert.equal(history.length, 250);
  assert(!JSON.stringify(history).includes('secret'));
  const many = new Map([['section', new Set(Array.from({ length: 300 }, (_, i) => 'key' + i))]]);
  assert.equal(mergeHistory([], many)[0][1].length, 200);
  assert.notEqual(historyKey('file:///a'), historyKey('file:///b'));
});

test('scalar diagnostic positions map to UTF-16 and handle BOM and EOL', () => {
  assert.deepEqual(diagnosticOffsets('\uFEFF😀x', 2, true), [3, 4]);
  assert.deepEqual(diagnosticOffsets('😀x', 1), [0, 2]);
  assert.deepEqual(diagnosticOffsets('😀x', 3), [3, 3]);
  assert.deepEqual(diagnosticOffsets('', 99), [0, 0]);
});

test('formatting preserves source structure and Go values and assertions', () => {
  const fixtures = [
    '\uFEFFport:int=8080 # service\r\nenabled:bool=true\r\n',
    '[service]\n"a.b".name:string="x\\\"#y" // comment\n',
    '[[items]]\nname:string="one"\n[items.detail]\ncount:int=2\n---\nname="two"\n',
    'body:string="""\n  keep = this # text\n  /* untouched */\n"""\nnext=2',
    '/* comment\n  a=1\n*/\nkey = [\n  1,\n  2\n]\nother={ x = 1 }\n',
    '"escaped\\u002ekey" = "value"\npath . part:number=1.5\n'
  ];
  const pairs = fixtures.map(original => {
    const formatted = formatText(original);
    assert.equal(formatText(formatted), formatted);
    assert.equal((formatted.match(/\r\n/g) || []).length, (original.match(/\r\n/g) || []).length);
    assert.equal(formatted.endsWith('\n'), original.endsWith('\n'));
    const edits = formatEdits(original);
    assert(edits.every((e, i) => !i || edits[i - 1].end <= e.start));
    return [original, formatted];
  });
  assert.notEqual(pairs[0][0], pairs[0][1]);
  const result = spawnSync('go', ['run', './editors/vscode/test/semantic'], {
    cwd: path.resolve(__dirname, '../../..'), input: JSON.stringify(pairs), encoding: 'utf8', timeout: 120000
  });
  assert.equal(result.status, 0, result.stderr || String(result.error));
});

test('formatting leaves ambiguous and incomplete constructs alone', () => {
  const source = 'x=\ny = "unterminated\nz=[1,\n/* block\na=1\n*/\nbody="""\na=1\n"""\n';
  assert.equal(formatText(source), source);
});
