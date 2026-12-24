
import { createHash } from 'node:crypto';
import { parsePath, displayPath } from './editing';

export function historyKey(folderUri: string) {
  return 'fieldNamesV1.' + createHash('sha256').update(folderUri).digest('hex');
}

export function mergeHistory(previous: unknown, fields: Iterable<readonly [string, Iterable<string>]>) {
  const history = new Map<string, string[]>();
  function name(value: unknown) {
    if (typeof value !== 'string' || value.length > 512) return null;
    const path = parsePath(value);
    return path ? displayPath(path) : null;
  }
  for (const entry of Array.isArray(previous) ? previous : []) {
    if (!Array.isArray(entry) || !Array.isArray(entry[1])) continue;
    const section = entry[0] === '' ? '' : name(entry[0]);
    if (section === null) continue;
    history.set(section, [...new Set(entry[1].map(name).filter((value): value is string => value !== null))].slice(-200));
  }
  for (const [section, keys] of fields) {
    const merged = new Set([...(history.get(section) || []), ...keys]);
    history.delete(section);
    history.set(section, [...merged].slice(-200));
  }
  while (history.size > 250) history.delete(history.keys().next().value!);
  return [...history];
}


