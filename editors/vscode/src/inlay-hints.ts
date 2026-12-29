import type * as vscode from 'vscode';
import { cfxTokens } from './semantic-tokens';

export function cfxTypeHints(source: string) {
  if (source.length > 1_000_000) return [];
  const lines = source.split('\n');
  return cfxTokens(source).flatMap(token => {
    if (token.type !== 'property') return [];
    const end = token.start + token.length;
    const assignment = /^\s*=\s*(.*)$/.exec(lines[token.line].slice(end));
    if (!assignment) return [];
    const value = assignment[1];
    const type = value.startsWith('"') ? 'string' : value.startsWith('[') ? 'array' :
      value.startsWith('{') ? 'table' : /^(?:true|false)(?=\s|[,}\]#]|$)/.test(value) ? 'bool' :
      /^null(?=\s|[,}\]#]|$)/.test(value) ? 'null' :
      /^-?\d+\.\d+(?:[eE][+-]?\d+)?(?=\s|[,}\]#]|$)|^-?\d+[eE][+-]?\d+(?=\s|[,}\]#]|$)/.test(value) ? 'float' :
      /^-?\d+(?=\s|[,}\]#]|$)/.test(value) ? 'int' : undefined;
    return type ? [{ line: token.line, character: end, label: ': ' + type }] : [];
  });
}

export function registerInlayHints(context: vscode.ExtensionContext) {
  const vscode: typeof import('vscode') = require('vscode');
  context.subscriptions.push(vscode.languages.registerInlayHintsProvider('cfx', {
    provideInlayHints(doc, range, token) {
      const hints: vscode.InlayHint[] = [];
      for (const item of cfxTypeHints(doc.getText())) {
        if (token.isCancellationRequested) break;
        const position = new vscode.Position(item.line, item.character);
        if (!range.contains(position)) continue;
        const hint = new vscode.InlayHint(position, item.label, vscode.InlayHintKind.Type);
        hints.push(hint);
      }
      return hints;
    }
  }));
}
