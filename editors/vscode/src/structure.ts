import { scan, updateContinuation, parsePath, displayPath, assignmentLeft } from './editing';

export interface Span { line: number; start: number; end: number }
export interface Entry {
  kind: 'section' | 'array' | 'key'; path: string[]; scope: number;
  name: string; span: Span; endLine: number; type?: string; valueType?: string; valueStart?: number;
}

export function valueKind(value: string): string | undefined {
  const text = value.trim();
  if (text.startsWith('"')) return 'string';
  if (text.startsWith('[')) return 'array';
  if (text.startsWith('{')) return 'table';
  if (text === 'true' || text === 'false') return 'bool';
  if (text === 'null') return 'null';
  if (/^-?\d+$/.test(text)) return 'int';
  if (/^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(text)) return 'float';
  return undefined;
}

// Only recognize declarations on lines whose boundaries are unambiguous.
export function structure(lines: string[]): Entry[] {
  const entries: Entry[] = [], state: { mode?: string; brackets?: string[] } = {};
  let section: string[] = [], scope = 0, nextScope = 0, array: string[] = [];
  for (let line = 0; line < lines.length; line++) {
    const raw = lines[line], bom = line === 0 && raw.startsWith('\uFEFF') ? 1 : 0;
    const text = raw.slice(bom), continued = Boolean(state.brackets?.length || state.mode);
    const result = scan(text, state);
    updateContinuation(result, state);
    if (continued || (result.complex && !(result.eq >= 0 && result.mode === '"""')) || result.mode === '"') continue;
    const code = result.code.trim(), offset = bom + result.code.indexOf(code);
    if (code === '---' && array.length) { section = array; scope = ++nextScope; continue; }
    const header = /^(\[\[)(.+)(\]\])$|^(\[)(.+)(\])$/.exec(code);
    if (header) {
      const body = header[2] || header[5], path = parsePath(body.trim());
      if (!path) continue;
      const isArray = Boolean(header[1]);
      if (isArray) { array = path; scope = ++nextScope; }
      else if (!array.length || !array.every((p, i) => path[i] === p)) { array = []; scope = 0; }
      section = path;
      const start = offset + code.indexOf(body) + body.search(/\S/);
      entries.push({ kind: isArray ? 'array' : 'section', path, scope, name: displayPath(path),
        span: { line, start, end: start + body.trim().length }, endLine: line });
    } else if (result.eq >= 0) {
      const left = text.slice(0, result.eq).trim(), parsed = assignmentLeft(left);
      if (!parsed) continue;
      const assertion = /:\s*[A-Za-z]+\s*$/.exec(left);
      const key = (assertion ? left.slice(0, assertion.index) : left).trimEnd();
      const start = bom + text.indexOf(key);
      let valueStart = bom + result.eq + 1;
      while (/[ \t]/.test(raw[valueStart] || '')) valueStart++;
      entries.push({ kind: 'key', path: [...section, ...parsed.path], scope, name: displayPath(parsed.path),
        span: { line, start, end: start + key.length }, endLine: line, type: parsed.type,
        valueType: valueKind(result.code.slice(result.eq + 1)), valueStart });
      if (state.brackets?.length || state.mode) {
        // The scanner tracks the continuation on subsequent iterations.
      }
    }
  }
  const parents: Entry[] = [];
  for (const entry of entries) {
    if (entry.kind === 'key') continue;
    while (parents.length && (parents[parents.length - 1].scope !== entry.scope ||
      parents[parents.length - 1].path.length >= entry.path.length ||
      !parents[parents.length - 1].path.every((part, i) => entry.path[i] === part))) {
      const previous = parents.pop()!;
      previous.endLine = entry.span.line - 1;
      while (previous.endLine > previous.span.line && !lines[previous.endLine]?.trim()) previous.endLine--;
    }
    parents.push(entry);
  }
  for (const entry of parents) {
    entry.endLine = lines.length - 1;
    while (entry.endLine > entry.span.line && !lines[entry.endLine]?.trim()) entry.endLine--;
  }
  return entries;
}

export function atPosition(entries: Entry[], line: number, character: number): Entry | undefined {
  return entries.find(e => e.span.line === line && character >= e.span.start && character <= e.span.end);
}

export function renameTarget(entries: Entry[], entry: Entry): boolean {
  // Restrict renames to leaf assignments with no other occurrence or descendant.
  if (entry.kind !== 'key') return false;
  return !entries.some(other => other !== entry && other.scope === entry.scope &&
    entry.path.every((p, i) => other.path[i] === p));
}

export function valueFolds(lines: string[]): { start: number; end: number }[] {
  const state: { mode?: string; brackets?: string[] } = {};
  const stack: number[] = [], folds: { start: number; end: number }[] = [];
  let modeStart = -1;
  for (let line = 0; line < lines.length; line++) {
    const previousMode = state.mode;
    const result = scan(lines[line], state);
    if (previousMode && !state.mode && modeStart >= 0) {
      if (line > modeStart) folds.push({ start: modeStart, end: line });
      modeStart = -1;
    }
    if (!previousMode && (state.mode === '"""' || state.mode === 'block')) modeStart = line;
    if (!stack.length && result.eq < 0) continue;
    for (const [column, bracket] of result.brackets) {
      if (!stack.length && column <= result.eq) continue;
      if (bracket === '[' || bracket === '{') stack.push(line);
      else if (stack.length) {
        const start = stack.pop()!;
        if (line > start) folds.push({ start, end: line });
      }
    }
  }
  return folds;
}
