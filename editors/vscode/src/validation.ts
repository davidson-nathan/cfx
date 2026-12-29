import type { ChildProcessWithoutNullStreams } from 'node:child_process';
import type { ProcessOptions } from './process-types';

import { spawn } from 'node:child_process';
import { executableError } from './error-guidance';
import { explainDiagnostic } from './diagnostic-guidance';
const MAX_STDOUT_CHARS = 65536;

export type ValidationResult =
  | { kind: 'valid' | 'cancelled' }
  | { kind: 'invalid'; message: string; diagnostic?: ParserDiagnostic }
  | { kind: 'unavailable' | 'timeout' | 'failed'; message: string };

export interface ParserPosition { line: number; column: number; offset?: number }
export interface ParserDiagnostic { category?: string; position?: ParserPosition; related?: ParserPosition[]; message: string }

interface ParserResponse {
  valid?: boolean;
  diagnostics?: ParserDiagnostic[];
}

export function isParserDiagnostic(value: unknown): value is ParserDiagnostic {
  if (!value || typeof value !== 'object') return false;
  const issue = value as ParserDiagnostic;
  const position = (p: ParserPosition) => !!p && Number.isInteger(p.line) && p.line > 0 &&
    Number.isInteger(p.column) && p.column > 0;
  return typeof issue.message === 'string' && (issue.category === undefined || typeof issue.category === 'string') &&
    (issue.position === undefined || position(issue.position)) &&
    (issue.related === undefined || Array.isArray(issue.related) && issue.related.every(position));
}

// A job always resolves, including when cancelled or when the process cannot start.
export function validateText(command: string, text: string, { timeout = 15000, spawnProcess = spawn }: ProcessOptions = {}) {
  let child: ChildProcessWithoutNullStreams | undefined, timer: NodeJS.Timeout | undefined;
  let settled = false, timedOut = false, cancelled = false;
  let resolve!: (result: ValidationResult) => void;
  const promise = new Promise<ValidationResult>(r => { resolve = r; });
  function finish(result: ValidationResult) {
    if (settled) return;
    settled = true;
    clearTimeout(timer);
    resolve(result);
  }
  function stop() {
    if (child && !child.killed) child.kill('SIGKILL');
  }
  function cancel() {
    cancelled = true;
    stop();
    finish({ kind: 'cancelled' });
  }
  try {
    child = spawnProcess(command, ['validate', '--mode', 'cfx', '--json', '-'], {
      windowsHide: true, stdio: ['pipe', 'pipe', 'pipe']
    });
    let stderr = '', stdout = '', stdoutOverflow = false;
    child.stdout.setEncoding('utf8');
    child.stdout.on('data', chunk => {
      if (stdout.length + chunk.length > MAX_STDOUT_CHARS) stdoutOverflow = true;
      stdout += chunk.slice(0, MAX_STDOUT_CHARS - stdout.length);
    });
    child.stderr.setEncoding('utf8');
    child.stderr.on('data', chunk => { stderr = (stderr + chunk).slice(0, 8192); });
    child.on('error', error => finish({
      kind: 'unavailable', message: executableError(error)
    }));
    child.stdin.on('error', () => {}); // A process may exit before consuming stdin.
    child.on('close', code => {
      if (cancelled) finish({ kind: 'cancelled' });
      else if (timedOut) finish({ kind: 'timeout', message: 'CFX validation timed out. Try a smaller document and run CFX: Check CLI before retrying.' });
      else if (stdoutOverflow && code === 1) {
        finish({ kind: 'invalid', message: 'CFX validation output exceeded the display limit. Reduce the length of the reported key or value and run cfx validate in a terminal for details.' });
      }
      else {
        let result: ParserResponse | undefined;
        try { result = JSON.parse(stdout); } catch {}
        if (code === 0 && result?.valid === true) finish({ kind: 'valid' });
        else if (code === 1 && result?.valid === false && Array.isArray(result.diagnostics) &&
          isParserDiagnostic(result.diagnostics[0]) && result.diagnostics[0].position) {
          const { position, message } = result.diagnostics[0];
          finish({ kind: 'invalid', message: `cfx: ${position!.line}:${position!.column}: ${message}`, diagnostic: result.diagnostics[0] });
        } else if (code === 1 && result?.valid === false && Array.isArray(result.diagnostics) &&
          isParserDiagnostic(result.diagnostics[0])) {
          const diagnostic = result.diagnostics[0];
          finish({ kind: 'failed', message: explainDiagnostic(diagnostic.category, diagnostic.message) });
        } else finish({ kind: 'failed', message: 'CFX returned an unexpected validation response. Run CFX: Check CLI and update cfx.executable to a compatible version.' + (stderr.trim() ? ' Details: ' + stderr.trim() : '') });
      }
    });
    timer = setTimeout(() => {
      timedOut = true;
      stop();
      finish({ kind: 'timeout', message: 'CFX validation timed out. Try a smaller document and run CFX: Check CLI before retrying.' });
    }, timeout);
    child.stdin.end(text);
  } catch (error) {
    stop();
    finish({ kind: 'unavailable', message: executableError(error) });
  }
  return { promise, cancel };
}


