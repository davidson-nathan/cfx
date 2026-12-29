import * as vscode from 'vscode';
import { displayPath } from './editing';
import { entriesOf, rangeOf } from './editor-ranges';
import { atPosition, renameTarget, structure } from './structure';
import { workspaceDocuments } from './workspace-documents';
import { executable } from './cli';
import { validateText } from './validation';

export function registerNavigation(context: vscode.ExtensionContext, selector: vscode.DocumentSelector) {
  context.subscriptions.push(
    vscode.languages.registerDefinitionProvider(selector, {
      provideDefinition(doc, pos) {
        const entries = entriesOf(doc), entry = atPosition(entries, pos.line, pos.character);
        if (!entry) return;
        const parent = entries.filter(e => e !== entry && e.kind !== 'key' &&
          (e.scope === entry.scope || e.kind === 'array') && e.path.length < entry.path.length &&
          e.path.every((p, i) => p === entry.path[i]) && e.span.line <= entry.span.line && e.endLine >= entry.span.line)
          .sort((a, b) => b.path.length - a.path.length)[0];
        return parent && new vscode.Location(doc.uri, rangeOf(parent));
      }
    }),
    vscode.languages.registerReferenceProvider(selector, {
      async provideReferences(doc, pos, options, token) {
        const entry = atPosition(entriesOf(doc), pos.line, pos.character);
        if (!entry) return [];
        // CFX has declarations rather than runtime references. Report matching declarations.
        const docs = await workspaceDocuments(token), result: vscode.Location[] = [];
        for (const other of docs) {
          if (token.isCancellationRequested) break;
          for (const e of structure(other.text.split(/\r?\n/))) {
            if (!options.includeDeclaration && other.uri.toString() === doc.uri.toString() && e.span.line === entry.span.line) continue;
            if (e.kind === entry.kind && JSON.stringify(e.path) === JSON.stringify(entry.path))
              result.push(new vscode.Location(other.uri, rangeOf(e)));
          }
        }
        return result;
      }
    }),
    vscode.languages.registerRenameProvider(selector, {
      prepareRename(doc, pos) {
        const entries = entriesOf(doc), entry = atPosition(entries, pos.line, pos.character);
        if (!entry || !renameTarget(entries, entry) || entry.name !== displayPath([entry.path[entry.path.length - 1]]))
          throw new Error('This declaration cannot be renamed in place. Select a unique leaf assignment with a single key, or edit the path manually.');
        return { range: rangeOf(entry), placeholder: entry.name };
      },
      async provideRenameEdits(doc, pos, newName, token) {
        const entries = entriesOf(doc), entry = atPosition(entries, pos.line, pos.character);
        if (!entry || !renameTarget(entries, entry) || entry.name !== displayPath([entry.path[entry.path.length - 1]]))
          throw new Error('This declaration cannot be renamed in place. Select a unique leaf assignment or edit the path manually.');
        if (!/^[A-Za-z_-][A-Za-z0-9_-]*$/.test(newName))
          throw new Error('The new name must be a bare key starting with a letter, underscore, or hyphen. Use only letters, digits, underscores, and hyphens.');
        const next = [...entry.path.slice(0, -1), newName];
        if (entries.some(e => e !== entry && e.scope === entry.scope &&
          next.every((part, i) => e.path[i] === part))) throw new Error('That key already exists in this scope. Choose a different name or remove the existing declaration.');
        const version = doc.version, source = doc.getText(), range = rangeOf(entry);
        const candidate = source.slice(0, doc.offsetAt(range.start)) + newName + source.slice(doc.offsetAt(range.end));
        const command = executable(vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable'));
        const job = validateText(command, candidate);
        const subscription = token.onCancellationRequested(() => job.cancel());
        if (token.isCancellationRequested) job.cancel();
        const result = await job.promise;
        subscription.dispose();
        if (doc.version !== version || doc.isClosed)
          throw new Error('The document changed or closed during rename. Reopen it if needed and retry.');
        if (result.kind !== 'valid')
          throw new Error('Rename could not be validated. ' + ('message' in result ? result.message : 'Retry the rename.'));
        const edit = new vscode.WorkspaceEdit();
        edit.replace(doc.uri, range, newName);
        return edit;
      }
    })
  );
}
