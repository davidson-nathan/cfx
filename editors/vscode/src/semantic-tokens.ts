import type * as vscode from 'vscode';
import { structure } from './structure';

const types = ['property', 'namespace', 'type', 'string', 'number', 'boolean', 'keyword'] as const;
type TokenType = typeof types[number];
export interface CfxToken { line: number; start: number; length: number; type: TokenType; declaration: boolean }

function tripleEnd(text: string, start: number): number {
  for (let i = start; i < text.length; i++) {
    if (text[i] === '\\') i++;
    else if (text.startsWith('"""', i)) return i;
  }
  return -1;
}

// The structural scanner identifies declaration paths. This lexer also handles
// values inside collections and skips comments and multiline string bodies.
export function cfxTokens(source: string): CfxToken[] {
  if (source.length > 1_000_000) return [];
  const lines = source.split('\n'), entries = structure(lines);
  const declarations = new Map<number, { start: number; end: number; type: TokenType }[]>();
  for (const entry of entries) {
    const spans = declarations.get(entry.span.line) || [];
    spans.push({ start: entry.span.start, end: entry.span.end, type: entry.kind === 'key' ? 'property' : 'namespace' });
    if (entry.kind === 'key' && entry.type) {
      const line = lines[entry.span.line];
      const match = /^\s*:\s*([A-Za-z]+)/.exec(line.slice(entry.span.end));
      if (match) {
        const start = entry.span.end + match[0].lastIndexOf(match[1]);
        spans.push({ start, end: start + match[1].length, type: 'type' });
      }
    }
    declarations.set(entry.span.line, spans);
  }
  const result: CfxToken[] = [];
  let mode = '';
  const lex = /"(?:\\.|[^"\\])*"|-?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?|[A-Za-z_-][A-Za-z0-9_-]*/y;
  for (let line = 0; line < lines.length; line++) {
    const text = lines[line];
    for (let i = 0; i < text.length;) {
      if (mode) {
        const end = mode === '"""' ? tripleEnd(text, i) : text.indexOf(mode, i);
        if (mode === '"""' && (end < 0 ? text.length : end + 3) > i)
          result.push({ line, start: i, length: (end < 0 ? text.length : end + 3) - i, type: 'string', declaration: false });
        if (end < 0) break;
        i = end + mode.length; mode = ''; continue;
      }
      if (text.startsWith('//', i) || text[i] === '#') break;
      if (text.startsWith('/*', i)) { mode = '*/'; i += 2; continue; }
      if (text.startsWith('"""', i)) {
        const end = tripleEnd(text, i + 3);
        const length = end < 0 ? text.length - i : end + 3 - i;
        result.push({ line, start: i, length, type: 'string', declaration: false });
        i += length;
        if (end < 0) mode = '"""';
        continue;
      }
      lex.lastIndex = i;
      const match = lex.exec(text);
      if (!match) { i++; continue; }
      const word = match[0], start = i;
      i += word.length;
      const span = declarations.get(line)?.find(s => start >= s.start && i <= s.end);
      let type: TokenType | undefined = span?.type;
      if (!type) {
        const rest = text.slice(i);
        if (/^\s*(?:\.\s*(?:[A-Za-z_-][\w-]*|"[^"]*")\s*)*(?::\s*[A-Za-z]+\s*)?=/.test(rest) &&
            /^(?:"|[A-Za-z_-])/.test(word)) type = 'property';
        else if (/\:\s*$/.test(text.slice(0, start)) && /^(?:string|int|float|bool|number|null|array|table)$/.test(word)) type = 'type';
        else if (word[0] === '"') type = 'string';
        else if (/^-?(?:\d|\.\d)/.test(word)) type = 'number';
        else if (word === 'true' || word === 'false') type = 'boolean';
        else if (word === 'null') type = 'keyword';
      }
      if (type) result.push({ line, start, length: word.length, type, declaration: type === 'property' || type === 'namespace' });
    }
  }
  return result;
}

export function registerSemanticTokens(context: vscode.ExtensionContext) {
  const vscode: typeof import('vscode') = require('vscode');
  const cfxSemanticLegend = new vscode.SemanticTokensLegend([...types], ['declaration']);
  context.subscriptions.push(vscode.languages.registerDocumentSemanticTokensProvider('cfx', {
    provideDocumentSemanticTokens(doc, token) {
      const builder = new vscode.SemanticTokensBuilder(cfxSemanticLegend);
      for (const item of cfxTokens(doc.getText())) {
        if (token.isCancellationRequested) break;
        builder.push(item.line, item.start, item.length, types.indexOf(item.type), item.declaration ? 1 : 0);
      }
      return builder.build();
    }
  }, cfxSemanticLegend));
}
