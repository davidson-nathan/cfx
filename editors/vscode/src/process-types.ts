import type { ChildProcessWithoutNullStreams } from 'node:child_process';

export type SpawnProcess = (
  command: string,
  args: string[],
  options: { windowsHide: boolean; stdio: ['pipe', 'pipe', 'pipe'] }
) => ChildProcessWithoutNullStreams;

export interface ProcessOptions {
  timeout?: number;
  spawnProcess?: SpawnProcess;
}
