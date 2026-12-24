
import * as vscode from 'vscode';
import { existsSync } from 'node:fs';
import * as path from 'node:path';
import { analyze, diagnosticOffsets } from './editing';
import { completions } from './completions';
import { validateText } from './validation';
import { formatText, minimalEdit } from './format';
import { historyKey, mergeHistory } from './history';

const isCfx = (doc: vscode.TextDocument) => doc.languageId === 'cfx';
const linesOf = (doc: vscode.TextDocument) => doc.getText().split(/\r?\n/);

function parserDiagnostic(doc: vscode.TextDocument, error: string) {
  const match = /^cfx: ([1-9]\d*):([1-9]\d*): /.exec(error);
  let range = new vscode.Range(0, 0, 0, 0);
  if (match && Number(match[1]) <= doc.lineCount) {
    const line = Number(match[1]) - 1;
    const [start, end] = diagnosticOffsets(doc.lineAt(line).text, Number(match[2]), line === 0);
    range = new vscode.Range(line, start, line, end);
  }
  const diagnostic = new vscode.Diagnostic(range, match ? error.slice(match[0].length) : error);
  diagnostic.source = 'cfx';
  return diagnostic;
}

function registerValidation(context: vscode.ExtensionContext) {
  const diagnostics = vscode.languages.createDiagnosticCollection('cfx');
  const pending = new Map<vscode.TextDocument, { version: number; timer?: NodeJS.Timeout; process?: ReturnType<typeof validateText> }>();
  const bundled = path.join(__dirname, '..', 'bin', process.platform === 'win32' ? 'cfx.exe' : 'cfx');
  function cancel(doc: vscode.TextDocument) {
    const job = pending.get(doc);
    if (!job) return;
    pending.delete(doc);
    clearTimeout(job.timer);
    job.process?.cancel();
  }
  function validate(doc: vscode.TextDocument, manual = false) {
    cancel(doc);
    diagnostics.delete(doc.uri);
    if (!isCfx(doc)) return;
    const job: { version: number; timer?: NodeJS.Timeout; process?: ReturnType<typeof validateText> } = { version: doc.version };
    pending.set(doc, job);
    job.timer = setTimeout(async () => {
      const command = vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable') ||
        (existsSync(bundled) ? bundled : 'cfx');
      job.process = validateText(command, doc.getText());
      const result = await job.process.promise;
      if (pending.get(doc) !== job) return;
      pending.delete(doc);
      if (doc.isClosed || doc.version !== job.version) return;
      if (result.kind === 'invalid') {
        diagnostics.set(doc.uri, [parserDiagnostic(doc, result.message)]);
        if (manual) void vscode.commands.executeCommand('workbench.actions.view.problems');
      } else if (manual && result.kind === 'valid') {
        void vscode.window.showInformationMessage('CFX validation passed.');
      } else if (manual && result.kind !== 'cancelled') {
        void vscode.window.showWarningMessage('message' in result ? result.message : 'CFX validation failed.');
      }
    }, manual ? 0 : 300);
  }
  context.subscriptions.push(diagnostics,
    new vscode.Disposable(() => { for (const doc of pending.keys()) cancel(doc); }),
    vscode.workspace.onDidOpenTextDocument(doc => { if (isCfx(doc)) validate(doc); }),
    vscode.workspace.onDidChangeTextDocument(e => { if (isCfx(e.document)) validate(e.document); }),
    vscode.workspace.onDidChangeConfiguration(e => {
      if (e.affectsConfiguration('cfx.executable')) {
        vscode.workspace.textDocuments.filter(isCfx).forEach(doc => validate(doc));
      }
    }),
    vscode.workspace.onDidCloseTextDocument(doc => {
      cancel(doc);
      diagnostics.delete(doc.uri);
    }),
    vscode.commands.registerCommand('cfx.validate', () => {
      const doc = vscode.window.activeTextEditor?.document;
      if (doc && isCfx(doc)) validate(doc, true);
    }));
  vscode.workspace.textDocuments.filter(isCfx).forEach(doc => validate(doc));
}

function registerCompletions(context: vscode.ExtensionContext) {
  // Remove obsolete global caches which could contain configuration values.
  for (const key of ['learnedCfxWords', 'cfx-completions']) {
    void Promise.resolve(context.globalState.update(key, undefined)).catch(() => {});
  }
  // Legacy history was shared across roots. Migrate only when its root is unambiguous.
  const legacy = context.workspaceState.get('fields', []);
  const folders = vscode.workspace.workspaceFolders || [];
  const migration = (async () => {
    if (folders.length === 1) {
      const key = historyKey(folders[0].uri.toString());
      if (!context.workspaceState.get(key)) {
        await context.workspaceState.update(key, mergeHistory(legacy, []));
      }
    }
    await context.workspaceState.update('fields', undefined);
  })().catch(() => {});
  const writes = new Map<string, Promise<void>>();
  function folderKey(doc: vscode.TextDocument) {
    const folder = vscode.workspace.getWorkspaceFolder(doc.uri);
    return folder && historyKey(folder.uri.toString());
  }
  function read(key: string | undefined): Map<string, string[]> {
    return key ? new Map(mergeHistory(context.workspaceState.get(key, []), [])) : new Map();
  }
  context.subscriptions.push(vscode.workspace.onDidSaveTextDocument(doc => {
    const key = folderKey(doc);
    if (!isCfx(doc) || !key) return;
    const fields = analyze(linesOf(doc)).fields;
    const write = (writes.get(key) || migration).catch(() => {}).then(() => {
      const previous = context.workspaceState.get(key, []);
      return context.workspaceState.update(key, mergeHistory(previous, fields));
    });
    writes.set(key, write);
    void write.catch(() => {});
  }));
  context.subscriptions.push(vscode.languages.registerCompletionItemProvider('cfx', {
    provideCompletionItems(doc, position) {
      return completions(linesOf(doc), position, read(folderKey(doc))).map(info => {
        const item = new vscode.CompletionItem(info.label, vscode.CompletionItemKind[info.kind]);
        item.detail = info.detail;
        item.range = new vscode.Range(position.line, info.start, position.line, info.end);
        if (info.snippet) item.insertText = new vscode.SnippetString(info.snippet);
        if (info.sortText) item.sortText = info.sortText;
        if (info.filterText) item.filterText = info.filterText;
        return item;
      });
    }
  }, '.', ':', '=', '[', '"'));
}

export function activate(context: vscode.ExtensionContext) {
  registerValidation(context);
  registerCompletions(context);
  context.subscriptions.push(vscode.languages.registerDocumentFormattingEditProvider('cfx', {
    async provideDocumentFormattingEdits(doc, _options, token) {
      const version = doc.version, source = doc.getText();
      const command = vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable') ||
        (existsSync(path.join(__dirname, '..', 'bin', process.platform === 'win32' ? 'cfx.exe' : 'cfx'))
          ? path.join(__dirname, '..', 'bin', process.platform === 'win32' ? 'cfx.exe' : 'cfx') : 'cfx');
      const job = formatText(command, source);
      const subscription = token?.onCancellationRequested(() => job.cancel());
      if (token?.isCancellationRequested) job.cancel();
      try {
        const result = await job.promise;
        if (result === null || token?.isCancellationRequested || doc.isClosed || doc.version !== version) return [];
        const edit = minimalEdit(source, result);
        return edit ? [vscode.TextEdit.replace(
          new vscode.Range(doc.positionAt(edit.start), doc.positionAt(edit.end)), edit.text)] : [];
      } finally { subscription?.dispose(); }
    }
  }), vscode.commands.registerCommand('cfx.format', () => {
    if (vscode.window.activeTextEditor?.document.languageId === 'cfx') {
      return vscode.commands.executeCommand('editor.action.formatDocument');
    }
  }));
}


