import { registerSemanticTokens } from './semantic-tokens';
import { registerInlayHints } from './inlay-hints';

import * as vscode from 'vscode';
import { analyze } from './editing';
import { toDiagnostic } from './diagnostics';
import { explainDiagnostic } from './diagnostic-guidance';
import { registerQuickFixes } from './quick-fixes';
import { registerLanguage } from './language';
import { registerCommands } from './commands';
import { registerWorkspaceTools } from './workspace-tools';
import { completions } from './completions';
import { validateText } from './validation';
import { formatText, minimalEdit } from './format';
import { historyKey, mergeHistory } from './history';
import { executable } from './cli';
import { showFailure } from './notifications';

const isCfx = (doc: vscode.TextDocument) => doc.languageId === 'cfx';
const linesOf = (doc: vscode.TextDocument) => doc.getText().split(/\r?\n/);

function registerValidation(context: vscode.ExtensionContext, output: vscode.OutputChannel) {
  const diagnostics = vscode.languages.createDiagnosticCollection('cfx');
  const pending = new Map<vscode.TextDocument, { version: number; timer?: NodeJS.Timeout; process?: ReturnType<typeof validateText> }>();
  const status = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 10);
  const states = new Map<vscode.TextDocument, string>();
  const failures = new Map<vscode.TextDocument, string>();
  function refreshStatus() {
    const doc = vscode.window.activeTextEditor?.document;
    if (!doc || !isCfx(doc)) { status.hide(); return; }
    status.text = '$(check) CFX ' + (states.get(doc) || 'Ready');
    status.tooltip = failures.get(doc) || 'Validate CFX document';
    status.command = 'cfx.validate';
    status.show();
  }
  function cancel(doc: vscode.TextDocument) {
    const job = pending.get(doc);
    if (!job) return;
    pending.delete(doc);
    clearTimeout(job.timer);
    job.process?.cancel();
  }
  function validate(doc: vscode.TextDocument, manual = false, onSave = false) {
    cancel(doc);
    diagnostics.delete(doc.uri);
    if (!isCfx(doc)) return;
    if (!manual && !onSave && vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('validation') !== 'live') return;
    states.set(doc, 'Checking');
    refreshStatus();
    const job: { version: number; timer?: NodeJS.Timeout; process?: ReturnType<typeof validateText> } = { version: doc.version };
    pending.set(doc, job);
    job.timer = setTimeout(async () => {
      const command = executable(vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable'));
      job.process = validateText(command, doc.getText());
      const result = await job.process.promise;
      if (pending.get(doc) !== job) return;
      pending.delete(doc);
      if (doc.isClosed || doc.version !== job.version) return;
      if (result.kind === 'invalid') {
        failures.delete(doc);
        states.set(doc, 'Invalid');
        if (result.diagnostic) diagnostics.set(doc.uri, [toDiagnostic(doc, result.diagnostic)]);
        else diagnostics.set(doc.uri, [new vscode.Diagnostic(new vscode.Range(0, 0, 0, 0), result.message)]);
        if (manual) void vscode.commands.executeCommand('workbench.actions.view.problems');
      } else if (result.kind === 'valid') {
        failures.delete(doc);
        states.set(doc, 'Valid');
        if (manual) void vscode.window.showInformationMessage('CFX validation passed.');
      } else if ('message' in result) {
        states.set(doc, 'Unavailable');
        if (failures.get(doc) !== result.message) output.appendLine(result.message);
        failures.set(doc, result.message);
        if (manual) void showFailure('validation', result.message, output);
      }
      refreshStatus();
    }, manual ? 0 : 300);
  }
  context.subscriptions.push(diagnostics, status,
    vscode.window.onDidChangeActiveTextEditor(refreshStatus),
    vscode.workspace.onDidSaveTextDocument(doc => {
      if (isCfx(doc) && vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('validation') === 'save') validate(doc, false, true);
    }),
    new vscode.Disposable(() => { for (const doc of pending.keys()) cancel(doc); }),
    vscode.workspace.onDidOpenTextDocument(doc => { if (isCfx(doc)) validate(doc); }),
    vscode.workspace.onDidChangeTextDocument(e => {
      if (!isCfx(e.document)) return;
      states.delete(e.document);
      validate(e.document);
      refreshStatus();
    }),
    vscode.workspace.onDidChangeConfiguration(e => {
      if (e.affectsConfiguration('cfx.executable') || e.affectsConfiguration('cfx.validation')) {
        vscode.workspace.textDocuments.filter(isCfx).forEach(doc => validate(doc));
      }
    }),
    vscode.workspace.onDidCloseTextDocument(doc => {
      cancel(doc);
      states.delete(doc);
      failures.delete(doc);
      diagnostics.delete(doc.uri);
    }),
    vscode.commands.registerCommand('cfx.validate', () => {
      const doc = vscode.window.activeTextEditor?.document;
      if (doc && isCfx(doc)) validate(doc, true);
      else void vscode.window.showWarningMessage('Select a CFX document, then run CFX: Validate Document.');
    }));
  vscode.workspace.textDocuments.filter(isCfx).forEach(doc => validate(doc));
  refreshStatus();
  return diagnostics;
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
  const output = vscode.window.createOutputChannel('CFX');
  const diagnostics = registerValidation(context, output);
  context.subscriptions.push(output);
  registerCompletions(context);
  registerLanguage(context);
  registerSemanticTokens(context);
  registerInlayHints(context);
  registerQuickFixes(context, output);
  registerCommands(context, output);
  registerWorkspaceTools(context, diagnostics, output);
  let manualFormatting = false;
  context.subscriptions.push(vscode.languages.registerDocumentFormattingEditProvider('cfx', {
    async provideDocumentFormattingEdits(doc, _options, token) {
      const version = doc.version, source = doc.getText();
      const command = executable(vscode.workspace.getConfiguration('cfx', doc.uri).get<string>('executable'));
      const manual = manualFormatting;
      const job = formatText(command, source, { onFailure: message => {
        void (async () => {
          let detail = message;
          if (message.startsWith('CFX formatting failed.')) {
            const result = await validateText(command, source).promise;
            if (result.kind === 'invalid' && result.diagnostic) {
              const issue = result.diagnostic;
              detail = 'The document has a syntax error at ' + issue.position?.line + ':' + issue.position?.column +
                '. ' + explainDiagnostic(issue.category, issue.message);
            }
          }
          if (manual) await showFailure('formatting', detail, output);
          else output.appendLine(detail);
        })();
      } });
      const subscription = token?.onCancellationRequested(() => job.cancel());
      if (token?.isCancellationRequested) job.cancel();
      try {
        const result = await job.promise;
        if (result === null) {
          return [];
        }
        if (token?.isCancellationRequested || doc.isClosed || doc.version !== version) return [];
        const edit = minimalEdit(source, result);
        return edit ? [vscode.TextEdit.replace(
          new vscode.Range(doc.positionAt(edit.start), doc.positionAt(edit.end)), edit.text)] : [];
      } finally { subscription?.dispose(); }
    }
  }), vscode.commands.registerCommand('cfx.format', async () => {
    if (vscode.window.activeTextEditor?.document.languageId === 'cfx') {
      manualFormatting = true;
      try { await vscode.commands.executeCommand('editor.action.formatDocument'); }
      finally { manualFormatting = false; }
    } else void vscode.window.showWarningMessage('Select a CFX document before formatting.');
  }));
}


