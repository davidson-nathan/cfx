'use strict';
const { spawn } = require('node:child_process');

// Resolve to null on any failure. Only complete successful stdout is usable.
function formatText(command, source, { timeout = 15000, spawnProcess = spawn } = {}) {
  let child, timer, done = false, resolve;
  const promise = new Promise(r => { resolve = r; });
  const chunks = [];
  let size = 0;
  function finish(value) {
    if (done) return;
    done = true;
    clearTimeout(timer);
    resolve(value);
  }
  function cancel() {
    if (child && !child.killed) child.kill('SIGKILL');
    finish(null);
  }
  try {
    child = spawnProcess(command, ['fmt', '--mode', 'cfx', '-'], {
      windowsHide: true, stdio: ['pipe', 'pipe', 'pipe']
    });
    child.on('error', () => finish(null));
    child.stdin.on('error', () => finish(null));
    child.stderr.resume();
    child.stdout.on('data', chunk => {
      size += chunk.length;
      if (size > 64 * 1024 * 1024) cancel();
      else chunks.push(Buffer.from(chunk));
    });
    child.on('close', code => finish(code === 0 ? Buffer.concat(chunks).toString('utf8') : null));
    timer = setTimeout(cancel, timeout);
    child.stdin.end(source, 'utf8');
  } catch { cancel(); }
  return { promise, cancel };
}

// VS Code offsets use UTF-16. Keep surrogate pairs intact at both boundaries.
function minimalEdit(before, after) {
  if (before === after) return null;
  let start = 0, end = before.length, tail = after.length;
  while (start < end && start < tail && before[start] === after[start]) start++;
  const low = c => c >= 0xdc00 && c <= 0xdfff;
  if (start && low(before.charCodeAt(start))) start--;
  while (end > start && tail > start && before[end - 1] === after[tail - 1]) { end--; tail--; }
  if (low(before.charCodeAt(end))) { end++; tail++; }
  return { start, end, text: after.slice(start, tail) };
}
module.exports = { formatText, minimalEdit };
