import * as vscode from 'vscode';
import { structure, Entry } from './structure';
import { workspaceDocuments } from './workspace-documents';
import { registerSymbols } from './symbols';
import { registerNavigation } from './navigation';
import { registerHover } from './hover';
import { registerRangeProviders } from './range-providers';

export function registerLanguage(context: vscode.ExtensionContext) {
  const selector: vscode.DocumentSelector = { language: 'cfx' };
  let index: Promise<{ uri: vscode.Uri; entries: Entry[] }[]> | undefined;
  const invalidate = () => { index = undefined; };
  const watcher = vscode.workspace.createFileSystemWatcher('**/*.cfx');
  context.subscriptions.push(watcher, watcher.onDidCreate(invalidate), watcher.onDidChange(invalidate),
    watcher.onDidDelete(invalidate), vscode.workspace.onDidChangeTextDocument(e => {
      if (e.document.languageId === 'cfx') invalidate();
    }), vscode.workspace.onDidOpenTextDocument(invalidate), vscode.workspace.onDidCloseTextDocument(invalidate));
  function symbolsIndex() {
    if (!index) {
      const pending = workspaceDocuments().then(docs => docs.map(doc => ({
        uri: doc.uri, entries: structure(doc.text.split(/\r?\n/))
      })));
      index = pending;
      void pending.catch(() => { if (index === pending) index = undefined; });
    }
    return index;
  }
  registerSymbols(context, selector, symbolsIndex);
  registerNavigation(context, selector);
  registerHover(context, selector);
  registerRangeProviders(context, selector);
}
