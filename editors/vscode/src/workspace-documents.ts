import * as vscode from 'vscode';

export interface WorkspaceDocument { uri: vscode.Uri; text: string }
export async function workspaceDocuments(token?: vscode.CancellationToken,
  onReadError?: (uri: vscode.Uri, error: unknown) => void): Promise<WorkspaceDocument[]> {
  const uris = await vscode.workspace.findFiles('**/*.cfx', '**/{node_modules,.git,build}/**', 5001, token);
  if (uris.length > 5000) throw new Error('More than 5,000 CFX files were found. Open a smaller workspace folder or remove folders from the workspace, then retry.');
  const open = vscode.workspace.textDocuments.filter(doc => doc.languageId === 'cfx');
  const known = new Set(open.map(doc => doc.uri.toString()));
  const result: WorkspaceDocument[] = open.map(doc => ({ uri: doc.uri, text: doc.getText() }));
  for (const uri of uris) {
    if (token?.isCancellationRequested) break;
    if (!known.has(uri.toString())) {
      try {
        const bytes = await vscode.workspace.fs.readFile(uri);
        result.push({ uri, text: new TextDecoder('utf-8', { fatal: true }).decode(bytes) });
      } catch (error) { onReadError?.(uri, error); }
    }
  }
  return result;
}
