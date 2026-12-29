import { assignmentLeft, parsePath, scan } from './editing';
import type * as vscode from 'vscode';
import { executable } from './cli';

export interface QuickFix {
  title: string;
  start: number;
  end: number;
  replacement: string;
}

const scalar = /^(?:"(?:\\.|[^"\\])*"|true|false|null|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)$/;

function literalType(value: string): string | undefined {
  if (!scalar.test(value)) return undefined;
  if (value.startsWith('"')) return 'string';
  if (value === 'true' || value === 'false') return 'bool';
  if (value === 'null') return 'null';
  return /[.eE]/.test(value) ? 'float' : 'int';
}

// Only propose edits for a recognizable statement on the reported line.
// The caller validates the complete candidate with the CFX CLI before applying it.
export function quickFixes(source: string, lineNumber: number, character: number,
  category: string | undefined, message: string): QuickFix[] {
  const lines = source.split('\n');
  if (lineNumber < 0 || lineNumber >= lines.length) return [];
  const offset = lines.slice(0, lineNumber).reduce((n, line) => n + line.length + 1, 0);
  const line = lines[lineNumber].replace(/\r$/, '');
  const bom = lineNumber === 0 && line.startsWith('\uFEFF') ? 1 : 0;
  const state = { mode: '' };
  // Avoid interpreting text inside a multiline string or block comment as a statement.
  for (let i = 0; i < lineNumber; i++) scan(lines[i].replace(/\r$/, ''), state);
  if (state.mode) return [];
  const result = scan(line.slice(bom));
  const code = result.code;
  const base = offset + bom;
  const fixes: QuickFix[] = [];
  const add = (title: string, start: number, end: number, replacement: string) =>
    fixes.push({ title, start: base + start, end: base + end, replacement });
  const eq = result.eq, colon = result.colon;
  if ((category === 'type-assertion-mismatch' || category === 'unknown-type-assertion') && colon >= 0 && eq > colon) {
    const assertion = /^:\s*([A-Za-z]+)\s*$/.exec(code.slice(colon, eq));
    if (!assertion || !parsePath(code.slice(0, colon).trim()) ||
        character < colon + bom || character > eq + bom) return [];
    const value = code.slice(eq + 1).trim();
    const type = literalType(value);
    const nameStart = colon + assertion[0].indexOf(assertion[1]);
    if (type && type !== assertion[1]) add('Change assertion to ' + type, nameStart, nameStart + assertion[1].length, type);
    add('Remove type assertion', colon, eq, ' ');
  } else if (category === 'unexpected-token' && /expected '=' after assignment path|^expected '='$/.test(message)) {
    // Require a complete key (and optional assertion) followed by a scalar.
    const split = Math.max(0, character - bom);
    const left = code.slice(0, split);
    const right = code.slice(split).trim();
    if (assignmentLeft(left) && literalType(right) && /\s$/.test(left)) {
      add('Insert = after assignment path', left.trimEnd().length, split, ' = ');
    }
  } else if (category === 'unexpected-token' && /to close (?:array )?section/.test(message)) {
    const header = /^(\s*)(\[\[|\[)(.*?)(\s*)$/.exec(code);
    if (header && parsePath(header[3].trim()) && !header[3].includes(']')) {
      const end = code.trimEnd().length;
      const close = header[2] === '[[' ? ']]' : ']';
      add('Close section header', end, end, close);
    }
  } else if (category === 'invalid-string' && /line ending in basic string|unterminated string/.test(message) && eq >= 0) {
    const value = code.slice(eq + 1);
    // No escapes or comments in this conservative recovery.
    if (/^\s*"[^"\\\r\n]*$/.test(value) && code.length === line.length - bom) {
      add('Close quoted string', code.length, code.length, '"');
    }
  } else if (category === 'duplicate-key' && eq >= 0 && code.length === line.length - bom &&
      assignmentLeft(code.slice(0, eq)) && literalType(code.slice(eq + 1).trim())) {
    // Remove only a standalone scalar assignment, without discarding comments.
    const start = offset;
    const end = lineNumber + 1 < lines.length ? offset + lines[lineNumber].length + 1 : offset + line.length;
    if (!bom) fixes.push({ title: 'Remove duplicate assignment', start, end, replacement: '' });
  } else if (category === 'unexpected-token' && /expected a value/.test(message) && eq >= 0 &&
      !code.slice(eq + 1).trim() && assignmentLeft(code.slice(0, eq))) {
    const at = code.trimEnd().length;
    for (const value of ['true', 'false', '0', '""', 'null']) add('Insert ' + value + ' as value', at, at, ' ' + value);
  }
  return fixes;
}

export function registerQuickFixes(context: vscode.ExtensionContext, output: vscode.OutputChannel) {
  // Keep the edit generation usable in tests outside the VS Code extension host.
  const vscode: typeof import('vscode') = require('vscode');
  const { showFailure }: typeof import('./notifications') = require('./notifications');
  context.subscriptions.push(vscode.languages.registerCodeActionsProvider('cfx', {
    provideCodeActions(doc, _range, context) {
      const actions: vscode.CodeAction[] = [];
      for (const diagnostic of context.diagnostics) {
        if (diagnostic.source !== 'cfx' || typeof diagnostic.code !== 'string') continue;
        const position = diagnostic.range.start;
        // Diagnostic messages include user guidance after the original CLI message.
        const message = diagnostic.message.split('\n')[0];
        for (const fix of quickFixes(doc.getText(), position.line, position.character, diagnostic.code, message)) {
          const range = new vscode.Range(doc.positionAt(fix.start), doc.positionAt(fix.end));
          const action = new vscode.CodeAction(fix.title + ' and validate', vscode.CodeActionKind.QuickFix);
          action.diagnostics = [diagnostic];
          action.command = { title: action.title, command: 'cfx.applyQuickFix', arguments: [doc.uri, doc.version, range, fix.replacement] };
          actions.push(action);
        }
      }
      return actions;
    }
  }, { providedCodeActionKinds: [vscode.CodeActionKind.QuickFix] }));
  context.subscriptions.push(vscode.commands.registerCommand('cfx.applyQuickFix',
    async (uri: vscode.Uri, version: number, range: vscode.Range, replacement: string) => {
      try {
        const doc = await vscode.workspace.openTextDocument(uri);
        if (doc.version !== version) throw new Error('The document changed after the fix was offered. Request the quick fix again.');
        const source = doc.getText(), start = doc.offsetAt(range.start), end = doc.offsetAt(range.end);
        const candidate = source.slice(0, start) + replacement + source.slice(end);
        const command = executable(vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable'));
        const { validateText } = await import('./validation.js');
        const result = await validateText(command, candidate).promise;
        if (result.kind !== 'valid') throw new Error('The proposed correction did not pass validation. ' +
          ('message' in result ? result.message : 'Run CFX: Validate Document and fix the remaining errors.'));
        if (doc.isClosed || doc.version !== version) throw new Error('The document was closed or edited while CFX was running. Request the quick fix again.');
        const changes = new vscode.WorkspaceEdit();
        changes.replace(uri, range, replacement);
        if (!await vscode.workspace.applyEdit(changes)) throw new Error('VS Code could not apply the edit. Check that the document is still open and writable, then retry.');
      } catch (error) { void showFailure('quick fix', error, output); }
    }));
}
