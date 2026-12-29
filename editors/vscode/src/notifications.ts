import * as vscode from 'vscode';
import { errorMessage } from './error-guidance';

export async function showFailure(operation: string, error: unknown, output?: vscode.OutputChannel) {
  const message = 'CFX ' + operation + ' failed. ' + errorMessage(error);
  output?.appendLine(message);
  const actions = operation === 'CLI check' ? ['Open CFX Settings'] : ['Check CLI', 'Open CFX Settings'];
  if (output) actions.push('Show Output');
  const choice = await vscode.window.showWarningMessage(message, ...actions);
  if (choice === 'Check CLI') await vscode.commands.executeCommand('cfx.checkCli');
  else if (choice === 'Open CFX Settings')
    await vscode.commands.executeCommand('workbench.action.openSettings', 'cfx.executable');
  else if (choice === 'Show Output') output?.show(true);
}
