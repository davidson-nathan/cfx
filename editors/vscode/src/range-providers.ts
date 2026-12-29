import * as vscode from 'vscode';
import { entriesOf, linesOf, rangeOf } from './editor-ranges';
import { valueFolds } from './structure';

export function registerRangeProviders(context: vscode.ExtensionContext, selector: vscode.DocumentSelector) {
  context.subscriptions.push(
    vscode.languages.registerFoldingRangeProvider(selector, {
      provideFoldingRanges(doc) {
        const regions = entriesOf(doc).filter(e => e.kind !== 'key' && e.endLine > e.span.line)
          .map(e => new vscode.FoldingRange(e.span.line, e.endLine, vscode.FoldingRangeKind.Region));
        return [...regions, ...valueFolds(linesOf(doc)).map(f => new vscode.FoldingRange(f.start, f.end))];
      }
    }),
    vscode.languages.registerSelectionRangeProvider(selector, {
      provideSelectionRanges(doc, positions) {
        const entries = entriesOf(doc);
        return positions.map(pos => {
          const line = doc.lineAt(pos.line);
          const entry = entries.find(e => e.span.line === pos.line);
          let parent: vscode.SelectionRange | undefined;
          const section = entries.filter(e => e.kind !== 'key' && e.span.line <= pos.line && e.endLine >= pos.line).pop();
          if (section) parent = new vscode.SelectionRange(new vscode.Range(section.span.line, 0, section.endLine, doc.lineAt(section.endLine).text.length));
          if (entry?.kind === 'key' && entry.valueStart !== undefined && pos.character >= entry.valueStart) {
            const valueRange = new vscode.Range(pos.line, entry.valueStart, pos.line, line.text.length);
            return new vscode.SelectionRange(valueRange, new vscode.SelectionRange(line.range, parent));
          }
          const lineRange = new vscode.SelectionRange(line.range, parent);
          return entry && rangeOf(entry).contains(pos) ? new vscode.SelectionRange(rangeOf(entry), lineRange) : lineRange;
        });
      }
    })
  );
}
