'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { explainDiagnostic } = require('../out/diagnostic-guidance');

test('every stable diagnostic category retains the cause and supplies a repair', () => {
  const categories = [
    'invalid-mode', 'invalid-utf8', 'unexpected-token', 'invalid-key', 'invalid-string',
    'invalid-escape', 'invalid-number', 'integer-overflow', 'float-underflow',
    'non-finite-float', 'duplicate-key', 'duplicate-or-conflicting-section',
    'scalar-table-conflict', 'type-assertion-mismatch', 'unknown-type-assertion',
    'resource-limit', 'unsupported-representation', 'io-failure', 'invalid-edit-operation', 'abi-misuse'
  ];
  for (const category of categories) {
    const message = explainDiagnostic(category, 'Parser detail');
    assert.match(message, /^Parser detail\nHow to fix: .+/);
    assert.doesNotMatch(message, /reported location and the preceding line/);
  }
  assert.match(explainDiagnostic('future-category', 'Unknown failure'), /Validate Document/);
});

test('syntax guidance identifies the missing delimiter or assignment', () => {
  assert.match(explainDiagnostic('unexpected-token', "expected ',' or ']' in array"), /Separate array elements/);
  assert.match(explainDiagnostic('unexpected-token', "expected '=' after assignment path"), /port = 8080/);
  assert.match(explainDiagnostic('invalid-string', 'unterminated string'), /Close the quoted string/);
  assert.match(explainDiagnostic('unknown-type-assertion', 'unknown type assertion "str"'), /string, int/);
});
