import type { ChildProcessWithoutNullStreams } from 'node:child_process';
import type { ProcessOptions } from './process-types';

import { spawn } from 'node:child_process';
const MAX_STDOUT_CHARS = 65536;

export type ValidationResult =
  | { kind: 'valid' | 'cancelled' }
  | { kind: 'invalid' | 'unavailable' | 'timeout' | 'failed'; message: string };

interface ParserResponse {
  valid?: boolean;
  diagnostics?: { position?: { line: number; column: number }; message: string }[];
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
      kind: 'unavailable', message: (error as NodeJS.ErrnoException).code === 'ENOENT'
        ? 'CFX validation could not find cfx. Check cfx.executable or install cfx.'
        : 'CFX validation could not start cfx. Check cfx.executable.'
    }));
    child.stdin.on('error', () => {}); // A process may exit before consuming stdin.
    child.on('close', code => {
      if (cancelled) finish({ kind: 'cancelled' });
      else if (timedOut) finish({ kind: 'timeout', message: 'CFX validation timed out.' });
      else if (stdoutOverflow && code === 1) {
        finish({ kind: 'invalid', message: 'CFX validation output exceeded the display limit. Run cfx validate for details.' });
      }
      else {
        let result: ParserResponse | undefined;
        try { result = JSON.parse(stdout); } catch {}
        if (code === 0 && result?.valid === true) finish({ kind: 'valid' });
        else if (code === 1 && result?.valid === false && result.diagnostics?.[0]?.position) {
          const { position, message } = result.diagnostics[0];
          finish({ kind: 'invalid', message: `cfx: ${position!.line}:${position!.column}: ${message}` });
        } else finish({ kind: 'failed', message: 'CFX validation failed. Check cfx.executable and run cfx manually for details.' });
      }
    });
    timer = setTimeout(() => {
      timedOut = true;
      stop();
      finish({ kind: 'timeout', message: 'CFX validation timed out.' });
    }, timeout);
    child.stdin.end(text);
  } catch {
    stop();
    finish({ kind: 'unavailable', message: 'CFX validation could not start cfx. Check cfx.executable.' });
  }
  return { promise, cancel };
}


