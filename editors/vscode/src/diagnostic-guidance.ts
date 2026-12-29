// Keep the CLI's diagnostic text and add a next step for every category.
const fixes: Record<string, string> = {
  'invalid-mode': 'Select a supported mode: cfx, conf, or ini.',
  'invalid-utf8': 'Save the file as UTF-8 in VS Code (Save with Encoding), then validate again.',
  'unexpected-token': 'Check the syntax at this position and the preceding line for a missing separator or closing delimiter.',
  'invalid-key': 'Use a nonempty bare key or a quoted CFX key. Check each component of a dotted path.',
  'invalid-string': 'Check the opening and closing quotes and escape quotes inside a basic string.',
  'invalid-escape': 'Use a supported escape such as \\n, \\t, \\" or \\\\. Check any Unicode escape for the required hexadecimal digits.',
  'invalid-number': 'Use a valid number such as 12, -12, 0.5, or 1e3. Remove a leading + and include digits on both sides of a decimal point.',
  'integer-overflow': 'Use an integer within the signed 64-bit range, or use a string if the full digits must be preserved.',
  'float-underflow': 'Use a larger magnitude or store the value as a string if it must be preserved exactly.',
  'non-finite-float': 'Use a finite number within the supported range. CFX does not accept infinity or NaN.',
  'duplicate-key': 'Rename or remove the duplicate assignment in this scope. If a previous declaration is shown, use it to find the original.',
  'duplicate-or-conflicting-section': 'Rename or remove the conflicting section, or make its declaration consistent with the earlier one.',
  'scalar-table-conflict': 'A path is used as both a value and a table. Rename one of the paths or change the value to a table.',
  'type-assertion-mismatch': 'Change the value to match the declared type, or update or remove the assertion if it is unintended.',
  'unknown-type-assertion': 'Use string, int, float, bool, number, null, array, or table after the colon.',
  'resource-limit': 'Reduce the input size, nesting depth, or number of entries indicated by the error, then retry.',
  'unsupported-representation': 'Use a CFX representation supported by the target format, or choose another output format.',
  'io-failure': 'Check that the file exists and that VS Code can read or write it, then retry.',
  'invalid-edit-operation': 'Check the key path and value supplied to the edit command, then retry.',
  'abi-misuse': 'Check the CFX executable version with CFX: Check CLI and update cfx.executable if needed.'
};

function syntaxFix(message: string): string | undefined {
  if (/expected '='/.test(message)) return 'Put an equals sign between the key and its value, for example port = 8080.';
  if (/expected ',' or '\]'/.test(message)) return 'Separate array elements with commas and close the array with ].';
  if (/expected ',' or '}'/.test(message)) return 'Separate inline table entries with commas and close the table with }.';
  if (/expected '\]\]'/.test(message)) return 'Close the array section header with ]], for example [[servers]].';
  if (/expected '\]'/.test(message)) return 'Close the section header with ], for example [server].';
  if (/expected a type assertion name/.test(message)) return fixes['unknown-type-assertion'];
  if (/expected a value|invalid token in value/.test(message)) return 'Add a valid CFX value after =, such as 42, true, or "text".';
  if (/outside an array section/.test(message)) return 'Place --- between entries of a [[section]] array, or remove the separator.';
  if (/dotted keys are not valid inside inline tables/.test(message)) return 'Use a single key inside the inline table, or move the dotted assignment outside it.';
  if (/line ending in basic string|unterminated .*string|unterminated quoted value/.test(message))
    return 'Close the quoted string before the line ends, or use triple quotes for a CFX multiline string.';
  if (/top-level statement must end|unexpected content after section header/.test(message))
    return 'Put each statement on its own line; use # for a trailing comment.';
  if (/continuation lines are not supported/.test(message)) return 'Put each assignment on one line and repeat the key for separate entries.';
  if (/dotted sections are not valid|section name must be a bare key/.test(message))
    return 'Use a single bare section name in this format, or switch to CFX for dotted sections.';
  if (/multiline strings are not valid key|quoted key must not be empty/.test(message))
    return 'Use a nonempty single-line key, quoted if necessary.';
  if (/invalid comment or token|control character in comment/.test(message))
    return 'Remove the invalid character or close the block comment with */.';
  return undefined;
}

export function explainDiagnostic(category: string | undefined, message: string): string {
  const fix = syntaxFix(message) || (category && fixes[category]) ||
    'Check the reported location and the preceding line, then run CFX: Validate Document again.';
  return message + '\nHow to fix: ' + fix;
}
