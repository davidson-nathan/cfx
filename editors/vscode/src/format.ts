import type { ChildProcessWithoutNullStreams } from 'node:child_process';
import type { ProcessOptions } from './process-types';
import { spawn } from 'node:child_process';
import { executableError } from './error-guidance';

// Resolve to null on any failure. Only complete successful stdout is usable.
export function formatText(command: string, source: string,
  { timeout = 15000, spawnProcess = spawn, onFailure }: ProcessOptions & { onFailure?: (message: string) => void } = {}) {
  let child: ChildProcessWithoutNullStreams | undefined, timer: NodeJS.Timeout | undefined, done = false;
  let resolve!: (value: string | null) => void;
  const promise = new Promise<string | null>(r => { resolve = r; });
  const chunks: Buffer[] = [];
  let size = 0, stderr = '';
  function finish(value: string | null) {
    if (done) return;
    done = true;
    clearTimeout(timer);
    resolve(value);
  }
  function cancel() {
    if (child && !child.killed) child.kill('SIGKILL');
    finish(null);
  }
  function fail(message: string) {
    if (done) return;
    onFailure?.(message);
    cancel();
  }
  try {
    child = spawnProcess(command, ['fmt', '--mode', 'cfx', '-'], {
      windowsHide: true, stdio: ['pipe', 'pipe', 'pipe']
    });
    child.on('error', error => fail(executableError(error)));
    child.stdin.on('error', () => {}); // The CLI may exit before reading all input.
    child.stderr.setEncoding('utf8');
    child.stderr.on('data', chunk => { stderr = (stderr + chunk).slice(0, 8192); });
    child.stdout.on('data', chunk => {
      size += chunk.length;
      if (size > 64 * 1024 * 1024) fail('Formatted output exceeded 64 MiB. Format a smaller document.');
      else chunks.push(Buffer.from(chunk));
    });
    child.on('close', code => {
      if (code === 0) finish(Buffer.concat(chunks).toString('utf8'));
      else fail('CFX formatting failed. ' + (stderr.trim() || 'The CLI stopped without returning a result.') +
        ' Run CFX: Validate Document to locate syntax errors, or CFX: Check CLI to check the executable.');
    });
    timer = setTimeout(() => fail('CFX formatting timed out. Try a smaller document and run CFX: Check CLI.'), timeout);
    child.stdin.end(source, 'utf8');
  } catch (error) { fail(executableError(error)); }
  return { promise, cancel };
}

// VS Code offsets use UTF-16. Keep surrogate pairs intact at both boundaries.
export function minimalEdit(before: string, after: string) {
  if (before === after) return null;
  let start = 0, end = before.length, tail = after.length;
  while (start < end && start < tail && before[start] === after[start]) start++;
  const low = (c: number) => c >= 0xdc00 && c <= 0xdfff;
  if (start && low(before.charCodeAt(start))) start--;
  while (end > start && tail > start && before[end - 1] === after[tail - 1]) { end--; tail--; }
  if (low(before.charCodeAt(end))) { end++; tail++; }
  return { start, end, text: after.slice(start, tail) };
}

