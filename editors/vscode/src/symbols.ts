import * as vscode from 'vscode';
import { displayPath } from './editing';
import { entriesOf, rangeOf } from './editor-ranges';
import { Entry } from './structure';

export function registerSymbols(context: vscode.ExtensionContext, selector: vscode.DocumentSelector,
  symbolsIndex: () => Promise<{ uri: vscode.Uri; entries: Entry[] }[]>) {
  context.subscriptions.push(
    vscode.languages.registerDocumentSymbolProvider(selector, {
      provideDocumentSymbols(doc) {
        const entries = entriesOf(doc), roots: vscode.DocumentSymbol[] = [];
        const parents: { entry: Entry; symbol: vscode.DocumentSymbol }[] = [];
        for (const entry of entries) {
          const selection = rangeOf(entry);
          const range = new vscode.Range(selection.start, doc.lineAt(Math.min(entry.endLine, doc.lineCount - 1)).range.end);
          const kind = entry.kind === 'key' ? vscode.SymbolKind.Property :
            entry.kind === 'array' ? vscode.SymbolKind.Array : vscode.SymbolKind.Namespace;
          const symbol = new vscode.DocumentSymbol(entry.name, entry.type || entry.valueType || '', kind, range, selection);
          while (parents.length && (parents[parents.length - 1].entry.endLine < entry.span.line ||
            (entry.kind !== 'key' && parents[parents.length - 1].entry.path.length >= entry.path.length))) parents.pop();
          if (parents.length) parents[parents.length - 1].symbol.children.push(symbol);
          else roots.push(symbol);
          if (entry.kind !== 'key') parents.push({ entry, symbol });
        }
        return roots;
      }
    }),
    vscode.languages.registerWorkspaceSymbolProvider({
      async provideWorkspaceSymbols(query, token) {
        const docs = await symbolsIndex(), symbols: vscode.SymbolInformation[] = [];
        for (const doc of docs) {
          if (token.isCancellationRequested) break;
          for (const e of doc.entries) {
            const name = displayPath(e.path);
            if (name.toLowerCase().includes(query.toLowerCase())) symbols.push(new vscode.SymbolInformation(
              name, e.kind === 'key' ? vscode.SymbolKind.Property : vscode.SymbolKind.Namespace, '',
              new vscode.Location(doc.uri, rangeOf(e))));
          }
        }
        return symbols;
      }
    })
  );
}
