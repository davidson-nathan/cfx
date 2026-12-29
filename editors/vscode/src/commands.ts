import * as vscode from 'vscode';
import { executable, runCli, requireSuccess } from './cli';
import { minimalEdit } from './format';
import { structure } from './structure';
import { displayPath } from './editing';
import { readCliJson } from './error-guidance';
import { showFailure } from './notifications';

export const cliFor = (doc?: vscode.TextDocument) => executable(vscode.workspace.getConfiguration('cfx', doc?.uri).get<string>('executable'));
const active = () => vscode.window.activeTextEditor?.document;
const cfxActive = () => {
  const doc = active();
  if (!doc || doc.languageId !== 'cfx') throw new Error('Open or select a .cfx document, then run this command again.');
  return doc;
};
const showText = async (text: string, language = 'cfx') => {
  const supported = await vscode.languages.getLanguages();
  const doc = await vscode.workspace.openTextDocument({ content: text, language: supported.includes(language) ? language : 'plaintext' });
  await vscode.window.showTextDocument(doc, { preview: false });
};
async function applyResult(doc: vscode.TextDocument, version: number, source: string, output: string) {
  if (doc.isClosed || doc.version !== version) throw new Error('The document was closed or edited while CFX was running. Reopen it if needed and run the command again.');
  const edit = minimalEdit(source, output);
  if (!edit) { void vscode.window.showInformationMessage('CFX: No changes needed.'); return; }
  const changes = new vscode.WorkspaceEdit();
  changes.replace(doc.uri, new vscode.Range(doc.positionAt(edit.start), doc.positionAt(edit.end)), edit.text);
  if (!await vscode.workspace.applyEdit(changes)) throw new Error('VS Code could not apply the edit. Check that the document is still open and writable, then retry.');
}

export function registerCommands(context: vscode.ExtensionContext, output: vscode.OutputChannel) {
  const names: Record<string, string> = {
    checkCli: 'CLI check', formatCheck: 'format check', compare: 'comparison',
    merge: 'merge', query: 'query', set: 'set value', delete: 'delete key', convert: 'conversion'
  };
  function command(id: string, action: () => Promise<unknown>) {
    context.subscriptions.push(vscode.commands.registerCommand(id, async () => {
      try { await action(); }
      catch (error) { void showFailure(names[id.replace('cfx.', '')] || id, error, output); }
    }));
  }
  command('cfx.checkCli', async () => {
    const command = cliFor(active());
    const version = requireSuccess(await runCli(command, ['--version']), 'version check').trim();
    const fmt = await runCli(command, ['fmt', '--mode', 'cfx', '-'], 'port=1\n');
    const validation = await runCli(command, ['validate', '--mode', 'cfx', '--json', '-'], 'port=1\n');
    if (fmt.code !== 0) requireSuccess(fmt, 'format capability check');
    if (validation.code !== 0) requireSuccess(validation, 'validation capability check');
    if (fmt.stdout !== 'port = 1\n' || !readCliJson<{ valid: boolean }>(validation.stdout, 'CLI check')?.valid)
      throw new Error('The selected CLI returned unexpected formatting or validation results. Set cfx.executable to a compatible CFX version.');
    output.appendLine(version + ' — ' + command);
    void vscode.window.showInformationMessage(version + ' is ready.');
  });
  command('cfx.showOutput', async () => { output.show(true); });
  command('cfx.formatCheck', async () => {
    const doc = cfxActive();
    const result = await runCli(cliFor(doc), ['fmt', '--mode', 'cfx', '--check', '-'], doc.getText());
    if (result.code === 0) void vscode.window.showInformationMessage('CFX: Document is formatted.');
    else if (result.code === 1 && !result.stderr.trim()) void vscode.window.showInformationMessage('CFX: Formatting differs. Run CFX: Format Document to apply it.');
    else requireSuccess(result, 'format check');
  });
  command('cfx.compare', async () => {
    const doc = cfxActive(), source = doc.getText();
    const files = await vscode.window.showOpenDialog({ canSelectMany: false, filters: { CFX: ['cfx'] }, openLabel: 'Compare with saved file' });
    if (!files?.length) return;
    if (files[0].scheme !== 'file') throw new Error('The comparison requires a local file on the extension host. Save a local copy and select it.');
    const other = vscode.workspace.textDocuments.find(d => d.uri.toString() === files[0].toString());
    if (other?.isDirty) throw new Error('Save the comparison file first, or choose another file.');
    const result = await runCli(cliFor(doc), ['diff', '--mode', 'cfx', '--json', '--', files[0].fsPath, '-'], source);
    if (result.code > 1 || result.code !== 0 && result.stderr.trim()) requireSuccess(result, 'comparison');
    const report = readCliJson<{ changes: { kind: string; op: string; path: (string | number)[] }[] }>(result.stdout, 'comparison');
    if (!Array.isArray(report?.changes)) throw new Error('CFX returned an incompatible comparison result. Run CFX: Check CLI and update cfx.executable.');
    if (!report.changes.length) { void vscode.window.showInformationMessage('CFX: Configurations are semantically equal.'); return; }
    const rows = report.changes.map(c => c.op + ' ' + c.kind + ' ' + JSON.stringify(c.path));
    const choice = await vscode.window.showQuickPick(rows, { title: 'CFX semantic changes (saved file → active document)' });
    if (choice) { output.appendLine('Semantic changes'); rows.forEach(row => output.appendLine(row)); output.show(true); }
  });
  command('cfx.merge', async () => {
    const files = await vscode.window.showOpenDialog({ canSelectMany: true, filters: { CFX: ['cfx'] }, openLabel: 'Select saved CFX files' });
    if (!files || files.length < 2) return;
    if (files.some(f => f.scheme !== 'file')) throw new Error('Merging requires local files on the extension host. Save local copies and select them.');
    const order = await vscode.window.showQuickPick(['Last value wins', 'Reject conflicting values'], { title: 'CFX merge conflict policy' });
    if (!order) return;
    const remaining = files.map(f => f.fsPath), picked: string[] = [];
    while (remaining.length) {
      const choices = remaining.map(file => ({ label: file, file }));
      if (picked.length >= 2) choices.unshift({ label: 'Merge selected files', file: '' });
      const choice = await vscode.window.showQuickPick(choices, {
        title: 'Choose merge input ' + (picked.length + 1),
        placeHolder: 'Select the next file in merge order'
      });
      if (!choice) return;
      if (!choice.file) break;
      picked.push(choice.file);
      remaining.splice(remaining.indexOf(choice.file), 1);
    }
    const result = await runCli(cliFor(), ['merge', '--mode', 'cfx', '--conflict', order === 'Last value wins' ? 'last' : 'error', '--', ...picked]);
    await showText(requireSuccess(result, 'merge'));
  });
  const queries: string[] = [];
  command('cfx.query', async () => {
    const editor = vscode.window.activeTextEditor;
    const selected = editor && !editor.selection.isEmpty ? editor.document.getText(editor.selection) : '';
    let doc = editor?.document.languageId === 'cfx' ? editor.document : undefined;
    if (!doc) {
      const documents = vscode.workspace.textDocuments.filter(d => d.languageId === 'cfx' && !d.isClosed);
      const choice = await vscode.window.showQuickPick(documents.map(d => ({
        label: vscode.workspace.asRelativePath(d.uri), doc: d
      })), { title: 'Choose the CFX input document' });
      if (!choice) return;
      doc = choice.doc;
    }
    const source = doc.getText();
    let initial = selected || queries[0] || '.';
    if (queries.length && !selected) {
      const choice = await vscode.window.showQuickPick(['Enter query', ...queries], { title: 'CFX query' });
      if (!choice) return;
      initial = choice === 'Enter query' ? '.' : choice;
    }
    const query = await vscode.window.showInputBox({ title: 'CFX query', value: initial, prompt: 'Enter a CFX query expression' });
    if (query === undefined) return;
    const result = await runCli(cliFor(doc), ['query', '--mode', 'cfx', '--', query, '-'], source);
    const text = requireSuccess(result, 'query');
    if (!queries.includes(query)) queries.unshift(query);
    if (queries.length > 20) queries.pop();
    await showText(text);
  });
  for (const operation of ['set', 'delete'] as const) command('cfx.' + operation, async () => {
    const doc = cfxActive(), source = doc.getText(), version = doc.version;
    const paths = [...new Set(structure(source.split(/\r?\n/)).filter(e => e.kind === 'key' && e.scope === 0)
      .map(e => displayPath(e.path)))];
    const choice = await vscode.window.showQuickPick(['Enter a key path', ...paths], {
      title: operation === 'set' ? 'Set CFX key' : 'Delete CFX key'
    });
    if (!choice) return;
    const key = choice === 'Enter a key path' ? await vscode.window.showInputBox({
      prompt: 'Enter a key path, using quoted components where needed'
    }) : choice;
    if (!key) return;
    const value = operation === 'set' ? await vscode.window.showInputBox({ title: 'CFX value', prompt: 'Enter a CFX literal, such as 8080 or "localhost"' }) : undefined;
    if (operation === 'set' && value === undefined) return;
    const result = await runCli(cliFor(doc), [operation, '--mode', 'cfx', '--', '-', key, ...(operation === 'set' ? [value!] : [])], source);
    await applyResult(doc, version, source, requireSuccess(result, operation));
  });
  command('cfx.convert', async () => {
    const doc = active();
    const extension = doc?.uri.path.split('.').pop()?.toLowerCase();
    const mode = doc?.languageId === 'cfx' ? 'cfx' : extension === 'conf' || extension === 'ini' ? extension : undefined;
    if (!doc || !mode) throw new Error('Select a CFX, .conf, or .ini document to convert, then run the command again.');
    const source = doc.getText();
    const format = await vscode.window.showQuickPick(['cfx', 'conf', 'ini'], { title: 'Convert ' + mode.toUpperCase() + ' to' });
    if (!format) return;
    const proceed = await vscode.window.showWarningMessage('Conversion produces canonical output and may omit comments and type assertions.', { modal: true }, 'Convert');
    if (proceed !== 'Convert') return;
    const result = await runCli(cliFor(doc), ['query', '--mode', mode, '--output', format, '.'], source);
    await showText(requireSuccess(result, 'conversion'), format === 'cfx' ? 'cfx' : format);
  });
}
