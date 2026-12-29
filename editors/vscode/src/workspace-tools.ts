import * as vscode from 'vscode';
import { workspaceDocuments } from './workspace-documents';
import { cliFor } from './commands';
import { runCli, requireSuccess } from './cli';
import { ParserDiagnostic, isParserDiagnostic } from './validation';
import { toDiagnostic } from './diagnostics';
import { errorMessage, readCliJson } from './error-guidance';
import { showFailure } from './notifications';

export function registerWorkspaceTools(context: vscode.ExtensionContext, diagnostics: vscode.DiagnosticCollection, output: vscode.OutputChannel) {
  const workspaceUris = new Map<string, vscode.Uri>();
  context.subscriptions.push(vscode.commands.registerCommand('cfx.validateWorkspace', async () => {
    try {
      await vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: 'Validate CFX workspace', cancellable: true },
        async (progress, token) => {
          let skipped = 0;
          const files = await workspaceDocuments(token, (uri, error) => {
            skipped++;
            output.appendLine('Could not read ' + uri.toString() + '. Check file permissions and UTF-8 encoding. ' + errorMessage(error));
          });
          for (const uri of workspaceUris.values()) diagnostics.delete(uri);
          workspaceUris.clear();
          let invalid = 0, checked = 0;
          for (const file of files) {
            if (token.isCancellationRequested) break;
            const controller = new AbortController();
            const sub = token.onCancellationRequested(() => controller.abort());
            try {
              const command = cliFor(vscode.workspace.textDocuments.find(d => d.uri.toString() === file.uri.toString()));
              const result = await runCli(command, ['validate', '--mode', 'cfx', '--json', '-'], file.text, controller.signal);
              if (result.code > 1) requireSuccess(result, 'workspace validation');
              const report = readCliJson<{ valid: boolean; diagnostics: ParserDiagnostic[] }>(result.stdout, 'workspace validation');
              if (!report || typeof report.valid !== 'boolean' || !Array.isArray(report.diagnostics) ||
                !report.diagnostics.every(isParserDiagnostic))
                throw new Error('CFX returned an incompatible validation result. Run CFX: Check CLI and update cfx.executable.');
              if (!report.valid) {
                invalid++;
                // Open only invalid files so VS Code can map scalar columns to UTF-16 ranges.
                const doc = await vscode.workspace.openTextDocument(file.uri);
                diagnostics.set(file.uri, report.diagnostics.map(d => toDiagnostic(doc, d)));
                workspaceUris.set(file.uri.toString(), file.uri);
              }
              checked++;
              progress.report({ increment: 100 / Math.max(1, files.length), message: checked + '/' + files.length });
            } finally { sub.dispose(); }
          }
          if (invalid && !token.isCancellationRequested) await vscode.commands.executeCommand('workbench.actions.view.problems');
          if (!token.isCancellationRequested && skipped) {
            const choice = await vscode.window.showWarningMessage('CFX checked ' + checked + ' files; ' + skipped +
              ' could not be read. Check their permissions and UTF-8 encoding.', 'Show Output');
            if (choice) output.show(true);
          } else if (!token.isCancellationRequested) void vscode.window.showInformationMessage('CFX: Checked ' + checked + ' files, ' + invalid + ' invalid.');
        });
    } catch (error) {
      if (!(error instanceof Error && error.message.includes('cancelled')))
        void showFailure('workspace validation', error, output);
    }
  }));
}
