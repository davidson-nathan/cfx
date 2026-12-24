'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { formatText, minimalEdit } = require('../out/format');

test('shared formatter fixtures match CLI and editor text', async () => {
  const root = path.resolve(__dirname, '../../..');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cfx-format-'));
  const cli = path.join(dir, process.platform === 'win32' ? 'cfx.exe' : 'cfx');
  try {
    const build = spawnSync('go', ['build', '-o', cli, './cmd/cfx'], { cwd: root, encoding: 'utf8' });
    assert.equal(build.status, 0, build.stderr);
    const fixtures = [];
    for (const mode of ['conf', 'ini', 'cfx']) {
      const fixtureDir = path.join(root, 'tests/fixtures/format', mode);
      for (const file of fs.readdirSync(fixtureDir).filter(name => name.endsWith('.' + mode))) {
        const stem = file.slice(0, -(mode.length + 1));
        fixtures.push({
          mode,
          source: fs.readFileSync(path.join(fixtureDir, file), 'utf8'),
          want: fs.readFileSync(path.join(fixtureDir, stem + '.expected.output'), 'utf8')
        });
      }
    }
    assert(fixtures.length > 0);
    for (const fixture of fixtures) {
      const result = spawnSync(cli, ['fmt', '--mode', fixture.mode], { input: fixture.source, encoding: 'utf8' });
      assert.equal(result.status, 0, result.stderr);
      assert.equal(result.stdout, fixture.want);
      if (fixture.mode === 'cfx') {
        const formatted = await formatText(cli, fixture.source).promise;
        assert.equal(formatted, fixture.want);
        const edit = minimalEdit(fixture.source, formatted);
        if (edit) assert.equal(fixture.source.slice(0, edit.start) + edit.text + fixture.source.slice(edit.end), formatted);
      }
    }
    assert.equal(await formatText(cli, 'a = [').promise, null);
    assert.equal(await formatText(cli + '.missing', 'a=1').promise, null);
    const cancelled = formatText(cli, 'a=1');
    cancelled.cancel();
    assert.equal(await cancelled.promise, null);
    assert.equal(minimalEdit('😀a', '😁a').start, 0);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});
