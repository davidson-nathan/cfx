'use strict';

const vscode = require('vscode');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
async function until(predicate, message) {
  for (let i = 0; i < 100; i++) {
    if (predicate()) return;
    await sleep(100);
  }
  throw new Error(message);
}

async function run() {
  const extension = vscode.extensions.getExtension('nathansan.cfx');
  assert(extension);
  await extension.activate();
  const config = vscode.workspace.getConfiguration('cfx');
  if (process.env.CFX_TEST_PACKAGED) {
    assert(fs.existsSync(path.join(extension.extensionPath, 'bin', process.platform === 'win32' ? 'cfx.exe' : 'cfx')));
    assert(!config.get('executable'));
  } else {
    await config.update('executable', process.env.CFX_TEST_CLI, vscode.ConfigurationTarget.Global);
  }
  const doc = await vscode.workspace.openTextDocument({ language: 'cfx', content: 'port:int = "bad"\n' });
  await vscode.window.showTextDocument(doc);
  const problems = () => vscode.languages.getDiagnostics(doc.uri);
  await until(() => problems().length > 0, 'Expected assertion diagnostic');
  assert.match(problems()[0].message, /assertion/);
  const fixes = await vscode.commands.executeCommand('vscode.executeCodeActionProvider',
    doc.uri, problems()[0].range, vscode.CodeActionKind.QuickFix.value);
  const fix = fixes.find(action => action.title.includes('Change assertion to string'));
  assert(fix && fix.command);
  await vscode.commands.executeCommand(fix.command.command, ...fix.command.arguments);
  await until(() => doc.getText().includes('port:string'), 'Quick fix was not applied');
  const edit = new vscode.WorkspaceEdit();
  edit.replace(doc.uri, new vscode.Range(0, 0, 1, 0), 'port:int=8080\n');
  assert(await vscode.workspace.applyEdit(edit));
  await until(() => problems().length === 0, 'Stale diagnostic remained');
  const items = await vscode.commands.executeCommand('vscode.executeCompletionItemProvider', doc.uri, new vscode.Position(0, 8));
  assert(items.items.some(item => item.label === 'int'));
  const edits = await vscode.commands.executeCommand('vscode.executeFormatDocumentProvider', doc.uri, {});
  assert(edits.length > 0);
  const structured = await vscode.workspace.openTextDocument({
    language: 'cfx', content: '[service]\nport:int = 8080\nname = "api"\n'
  });
  const symbols = await vscode.commands.executeCommand('vscode.executeDocumentSymbolProvider', structured.uri);
  assert(symbols.some(s => s.name === 'service' && s.children.some(c => c.name === 'port')));
  const hovers = await vscode.commands.executeCommand('vscode.executeHoverProvider', structured.uri, new vscode.Position(1, 2));
  assert(hovers.length > 0);
  const folds = await vscode.commands.executeCommand('vscode.executeFoldingRangeProvider', structured.uri);
  assert(folds.some(f => f.start === 0));
  const workspaceSymbols = await vscode.commands.executeCommand('vscode.executeWorkspaceSymbolProvider', 'service.port');
  assert(workspaceSymbols.some(s => s.name === 'service.port'));
  const selections = await vscode.commands.executeCommand('vscode.executeSelectionRangeProvider', structured.uri, [new vscode.Position(1, 14)]);
  assert(selections.length > 0);
  const rename = await vscode.commands.executeCommand('vscode.executeDocumentRenameProvider', structured.uri, new vscode.Position(1, 2), 'listen_port');
  assert(rename && rename.size > 0);
  await vscode.commands.executeCommand('cfx.validate');
  await config.update('executable', process.env.CFX_TEST_CLI + '.missing', vscode.ConfigurationTarget.Global);
  await sleep(800);
  assert.equal(problems().length, 0);
  await config.update('executable', process.env.CFX_TEST_CLI, vscode.ConfigurationTarget.Global);
  const rapid = new vscode.WorkspaceEdit();
  rapid.replace(doc.uri, new vscode.Range(0, 0, 1, 0), 'a=1\na=2\n');
  assert(await vscode.workspace.applyEdit(rapid));
  await until(() => problems().some(p => /duplicate/.test(p.message)), 'Expected duplicate key diagnostic');
  assert.equal(problems()[0].code, 'duplicate-key');
  assert.equal(problems()[0].relatedInformation[0].location.range.start.line, 0);
  await vscode.commands.executeCommand('cfx.validate');
  const completionDoc = await vscode.workspace.openTextDocument({
    language: 'cfx',
    content: 'a = 2\nz = 1\n[[products]]\nprice = 10\nname = "Hammer"\n---\nname = "Nail"\nprice = 5\n[alpha]\nvalue = "first"\n[zeta]\nvalue = "last"\nva'
  });
  const keys = await vscode.commands.executeCommand('vscode.executeCompletionItemProvider',
    completionDoc.uri, new vscode.Position(12, 2));
  assert(keys.items.some(item => item.label === 'value'));
  const stringEdit = new vscode.WorkspaceEdit();
  stringEdit.insert(completionDoc.uri, new vscode.Position(12, 2), ' = "las"');
  assert(await vscode.workspace.applyEdit(stringEdit));
  const values = await vscode.commands.executeCommand('vscode.executeCompletionItemProvider',
    completionDoc.uri, new vscode.Position(12, 8));
  assert(values.items.some(item => item.label === '"last"'));
  assert.equal(vscode.workspace.getConfiguration('editor', completionDoc).get('wordBasedSuggestions'), 'off');
  const file = path.join(path.dirname(process.env.CFX_TEST_CLI), 'unsaved.cfx');
  fs.writeFileSync(file, 'port:int = 8080\n');
  const saved = await vscode.workspace.openTextDocument(vscode.Uri.file(file));
  await vscode.window.showTextDocument(saved);
  const change = new vscode.WorkspaceEdit();
  change.replace(saved.uri, new vscode.Range(0, 0, 1, 0), 'port:int = "bad"\n');
  assert(await vscode.workspace.applyEdit(change));
  await until(() => vscode.languages.getDiagnostics(saved.uri).some(p => /assertion/.test(p.message)),
    'Expected diagnostic from unsaved file contents');
  assert.equal(fs.readFileSync(file, 'utf8'), 'port:int = 8080\n');
  await vscode.commands.executeCommand('workbench.action.revertAndCloseActiveEditor');
  await config.update('executable', undefined, vscode.ConfigurationTarget.Global);
  fs.writeFileSync(process.env.CFX_TEST_MARKER, 'passed');
}

module.exports = { run };
