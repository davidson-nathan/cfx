import * as vscode from 'vscode';
import { diagnosticOffsets } from './editing';
import { ParserDiagnostic, ParserPosition } from './validation';
import { explainDiagnostic } from './diagnostic-guidance';

function positionRange(doc: vscode.TextDocument, pos?: ParserPosition): vscode.Range {
  if (!pos || pos.line < 1 || pos.line > doc.lineCount) return new vscode.Range(0, 0, 0, 0);
  const line = pos.line - 1;
  const [start, end] = diagnosticOffsets(doc.lineAt(line).text, pos.column, line === 0);
  return new vscode.Range(line, start, line, end);
}

export function toDiagnostic(doc: vscode.TextDocument, issue: ParserDiagnostic): vscode.Diagnostic {
  const diagnostic = new vscode.Diagnostic(positionRange(doc, issue.position),
    explainDiagnostic(issue.category, issue.message), vscode.DiagnosticSeverity.Error);
  diagnostic.source = 'cfx';
  if (issue.category) diagnostic.code = issue.category;
  if (issue.related?.length) diagnostic.relatedInformation = issue.related.map(pos =>
    new vscode.DiagnosticRelatedInformation(new vscode.Location(doc.uri, positionRange(doc, pos)), 'First declaration'));
  return diagnostic;
}
