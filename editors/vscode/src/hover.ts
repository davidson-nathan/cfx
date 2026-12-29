import * as vscode from 'vscode';
import { displayPath } from './editing';
import { entriesOf, rangeOf } from './editor-ranges';
import { atPosition } from './structure';

export function registerHover(context: vscode.ExtensionContext, selector: vscode.DocumentSelector) {
  context.subscriptions.push(
    vscode.languages.registerHoverProvider(selector, {
      provideHover(doc, pos) {
        const entry = atPosition(entriesOf(doc), pos.line, pos.character);
        if (!entry) return;
        const contents = new vscode.MarkdownString();
        contents.appendText(displayPath(entry.path));
        contents.appendMarkdown('\n\n');
        contents.appendText(entry.kind === 'key' ?
          [entry.type && 'Declared type: ' + entry.type, entry.valueType && 'Value type: ' + entry.valueType].filter(Boolean).join('\n\n') || 'Assignment' :
          entry.kind === 'array' ? 'Array of tables' : 'Section');
        return new vscode.Hover(contents, rangeOf(entry));
      }
    })
  );
}
