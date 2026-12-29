import * as vscode from 'vscode';
import { structure, Entry } from './structure';

export const linesOf = (doc: vscode.TextDocument) => doc.getText().split(/\r?\n/);
export const rangeOf = (entry: Entry) => new vscode.Range(entry.span.line, entry.span.start, entry.span.line, entry.span.end);
export const entriesOf = (doc: vscode.TextDocument) => structure(linesOf(doc));
