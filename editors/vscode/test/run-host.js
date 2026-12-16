'use strict';

const { mkdtempSync, rmSync, existsSync, mkdirSync, writeFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const extension = path.resolve(__dirname, '..');
const root = path.resolve(extension, '../..');
const temp = mkdtempSync(path.join(tmpdir(), 'cfx-vscode-test-'));
try {
  const cli = path.join(temp, process.platform === 'win32' ? 'cfxq.exe' : 'cfxq');
  const build = spawnSync('go', ['build', '-o', cli, './cfxq'], { cwd: root, stdio: 'inherit' });
  if (build.status !== 0) throw new Error('Could not build cfxq');
  const code = process.env.CFX_VSCODE_BIN || (process.platform === 'win32' ? 'code.cmd' : 'code');
  const marker = path.join(temp, 'passed');
  const shared = ['--user-data-dir=' + path.join(temp, 'user'), '--extensions-dir=' + path.join(temp, 'extensions')];
  const vsixIndex = process.argv.indexOf('--vsix');
  let development = extension;
  if (vsixIndex >= 0) {
    const vsix = process.argv[vsixIndex + 1];
    if (!vsix) throw new Error('--vsix requires a package path');
    const install = spawnSync(code, [...shared, '--install-extension', path.resolve(vsix), '--force'], {
      stdio: 'inherit', shell: process.platform === 'win32', timeout: 120000
    });
    if (install.status !== 0) throw new Error('Could not install VSIX');
    // A separate development extension hosts the tests while CFX is installed normally.
    development = path.join(temp, 'harness');
    mkdirSync(development);
    writeFileSync(path.join(development, 'package.json'), JSON.stringify({
      name: 'smoke-harness', publisher: 'cfx-test', version: '0.0.1', engines: { vscode: '^1.85.0' }
    }));
  }
  const run = spawnSync(code, [
    '--wait', '--new-window', ...(vsixIndex < 0 ? ['--disable-extensions'] : []),
    '--skip-welcome', '--skip-release-notes', ...shared,
    '--extensionDevelopmentPath=' + development, '--extensionTestsPath=' + path.join(__dirname, 'host.js')
  ], {
    stdio: 'inherit', shell: process.platform === 'win32',
    env: { ...process.env, CFX_TEST_CLI: cli, CFX_TEST_MARKER: marker, CFX_TEST_PACKAGED: vsixIndex >= 0 ? '1' : '' },
    timeout: 180000
  });
  if (run.status !== 0 || !existsSync(marker)) throw new Error('VS Code smoke tests did not pass');
} finally {
  rmSync(temp, { recursive: true, force: true });
}
