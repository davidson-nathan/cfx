'use strict';

const { spawn } = require('node:child_process');

// A job always resolves, including when cancelled or when the process cannot start.
function validateText(command, text, { timeout = 15000, spawnProcess = spawn } = {}) {
  let child, timer, settled = false, timedOut = false, cancelled = false;
  let resolve;
  const promise = new Promise(r => { resolve = r; });
  function finish(result) {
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
    child = spawnProcess(command, ['--mode', 'cfx', 'empty', '-'], {
      windowsHide: true, stdio: ['pipe', 'ignore', 'pipe']
    });
    let stderr = '';
    child.stderr.setEncoding('utf8');
    child.stderr.on('data', chunk => { stderr = (stderr + chunk).slice(0, 8192); });
    child.on('error', error => finish({
      kind: 'unavailable', message: error.code === 'ENOENT'
        ? 'CFX validation could not find cfxq. Check cfx.executable or install cfxq.'
        : 'CFX validation could not start cfxq. Check cfx.executable.'
    }));
    child.stdin.on('error', () => {}); // A process may exit before consuming stdin.
    child.on('close', code => {
      if (cancelled) finish({ kind: 'cancelled' });
      else if (timedOut) finish({ kind: 'timeout', message: 'CFX validation timed out.' });
      else if (code === 0) finish({ kind: 'valid' });
      else if (code === 1 && /^cfxq: [1-9]\d*:[1-9]\d*: /.test(stderr.trim())) {
        finish({ kind: 'invalid', message: stderr.trim() });
      } else finish({ kind: 'failed', message: 'CFX validation failed. Check cfx.executable and run cfxq manually for details.' });
    });
    timer = setTimeout(() => {
      timedOut = true;
      stop();
      finish({ kind: 'timeout', message: 'CFX validation timed out.' });
    }, timeout);
    child.stdin.end(text);
  } catch {
    stop();
    finish({ kind: 'unavailable', message: 'CFX validation could not start cfxq. Check cfx.executable.' });
  }
  return { promise, cancel };
}

module.exports = { validateText };
