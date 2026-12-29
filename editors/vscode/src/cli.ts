import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import * as path from 'node:path';
import { executableError, operationGuidance } from './error-guidance';

export interface CliResult { code: number; stdout: string; stderr: string }
export function executable(override?: string): string {
  const bundled = path.join(__dirname, '..', 'bin', process.platform === 'win32' ? 'cfx.exe' : 'cfx');
  return override || (existsSync(bundled) ? bundled : 'cfx');
}

// Arguments are passed directly to the process. Document contents travel over stdin.
export function runCli(command: string, args: string[], input = '', signal?: AbortSignal): Promise<CliResult> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) { reject(new Error('CFX operation cancelled.')); return; }
    const child = spawn(command, args, { windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'] });
    const out: Buffer[] = [], err: Buffer[] = [];
    let size = 0, errorSize = 0, failure: Error | undefined;
    const stop = (reason: string) => {
      failure ||= new Error(reason);
      child.kill('SIGKILL');
    };
    const abort = () => stop('CFX operation cancelled.');
    const timer = setTimeout(() => stop('CFX operation timed out. Retry with a smaller input and check CFX: Check CLI.'), 15000);
    signal?.addEventListener('abort', abort, { once: true });
    const cleanup = () => { clearTimeout(timer); signal?.removeEventListener('abort', abort); };
    child.stdout.on('data', (chunk: Buffer) => {
      size += chunk.length;
      if (size > 64 * 1024 * 1024) stop('CFX output exceeded the 64 MiB limit. Use a smaller input or a more selective query.');
      else out.push(chunk);
    });
    child.stderr.on('data', (chunk: Buffer) => {
      errorSize += chunk.length;
      if (errorSize <= 8192) err.push(chunk);
    });
    child.stdin.on('error', () => {}); // Commands can exit before consuming stdin.
    child.on('error', error => { cleanup(); reject(new Error(executableError(error))); });
    child.on('close', code => {
      cleanup();
      if (failure) reject(failure);
      else if (code === null) reject(new Error('CFX terminated before completing the operation. Run CFX: Check CLI, then retry.'));
      else resolve({ code, stdout: Buffer.concat(out).toString('utf8'), stderr: Buffer.concat(err).toString('utf8') });
    });
    child.stdin.end(input, 'utf8');
  });
}

export function requireSuccess(result: CliResult, operation = 'operation'): string {
  if (result.code !== 0) {
    const detail = result.stderr.trim().slice(0, 8192) || 'The CLI exited with status ' + result.code + '.';
    throw new Error('CFX ' + operation + ' failed. ' + detail +
      '\nHow to fix: ' + operationGuidance(operation, detail));
  }
  return result.stdout;
}
