export interface Position { line: number; character: number }
interface ScanState { mode?: string; brackets?: string[] }
interface ScanResult {
  eq: number; code: string; mode: string; complex: boolean;
  brackets: [number, string][]; colon: number;
}
interface EditingContext extends ScanResult {
  section: string; used: Set<string>; offset: number; inside: boolean;
}
export interface Analysis {
  fields: Map<string, Set<string>>;
  strings: Map<string, Set<string>>;
  literals: { section: string; key: string; value: string }[];
  context?: EditingContext;
}


// This scanner supplies editing hints only. The CFX parser decides validity.
export function scan(line: string, state: ScanState = {}): ScanResult {
  let eq = -1, comment = line.length, complex = Boolean(state.mode);
  const brackets: [number, string][] = [];
  let colon = -1;
  for (let i = 0; i < line.length; i++) {
    if (state.mode === 'block') {
      complex = true;
      if (line.startsWith('*/', i)) { state.mode = ''; i++; }
    } else if (state.mode) {
      if (line[i] === '\\') i++;
      else if (line.startsWith(state.mode, i)) {
        i += state.mode.length - 1;
        state.mode = '';
      }
    } else if (line.startsWith('/*', i)) {
      complex = true;
      state.mode = 'block';
      i++;
    } else if (line.startsWith('//', i) || line[i] === '#') {
      comment = i;
      state.mode = 'comment';
      break;
    } else if (line[i] === '"') {
      state.mode = line.startsWith('"""', i) ? '"""' : '"';
      if (state.mode === '"""') complex = true;
      i += state.mode.length - 1;
    } else if (line[i] === '=' && eq < 0) eq = i;
    else if (line[i] === ':' && colon < 0) colon = i;
    else if ('[{}]'.includes(line[i])) brackets.push([i, line[i]]);
  }
  const mode = state.mode || '';
  if (mode === '"' || mode === 'comment') state.mode = '';
  return { eq, code: line.slice(0, comment), mode, complex, brackets, colon };
}

export function decodeStringContent(raw: string, partial = false): string | null {
  const escapes: Record<string, string> = { '"': '"', '\\': '\\', b: '\b', f: '\f', n: '\n', r: '\r', t: '\t' };
  let value = '';
  for (let i = 0; i < raw.length; i++) {
    if (raw[i] !== '\\') { value += raw[i]; continue; }
    if (++i === raw.length) return partial ? value : null;
    const escape = raw[i];
    if (Object.hasOwn(escapes, escape)) { value += escapes[escape]; continue; }
    if (escape !== 'u' && escape !== 'U') return null;
    const size = escape === 'u' ? 4 : 8;
    const hex = raw.slice(i + 1, i + 1 + size);
    if (!/^[\da-fA-F]*$/.test(hex)) return null;
    if (hex.length < size) return partial ? value : null;
    const scalar = parseInt(hex, 16);
    if (scalar > 0x10ffff || (scalar >= 0xd800 && scalar <= 0xdfff)) return null;
    value += String.fromCodePoint(scalar);
    i += size;
  }
  return value;
}

export function decodeKey(token: string) {
  if (token[0] !== '"') return token;
  const value = decodeStringContent(token.slice(1, -1));
  return value && !/[\u0000-\u001f\u007f-\u009f]/u.test(value) ? value : null;
}

export function parsePath(source: string): string[] | null {
  const parts = [];
  const token = /(?:[A-Za-z_-][A-Za-z0-9_-]*|"(?:\\.|[^"\\])+")/y;
  let i = 0;
  while (i < source.length) {
    while (/[ \t]/.test(source[i] || '') && i < source.length) i++;
    token.lastIndex = i;
    const match = token.exec(source);
    if (!match) return null;
    const part = decodeKey(match[0]);
    if (part === null) return null;
    parts.push(part);
    i = token.lastIndex;
    while (i < source.length && /[ \t]/.test(source[i])) i++;
    if (i === source.length) return parts;
    if (source[i++] !== '.') return null;
    if (i === source.length) return null;
  }
  return null;
}

export function displayPath(parts: string[]): string {
  return parts.map(p => /^[A-Za-z_-][A-Za-z0-9_-]*$/.test(p) ? p : JSON.stringify(p)).join('.');
}

export function assignmentLeft(left: string) {
  const assertion = /:\s*([A-Za-z]+)\s*$/.exec(left);
  const path = parsePath(assertion ? left.slice(0, assertion.index).trim() : left.trim());
  return path && displayPath(path) !== '---' ? { path, type: assertion?.[1].toLowerCase() } : null;
}

export function updateContinuation({ eq, brackets }: ScanResult, state: ScanState) {
  const continuing = Boolean(state.brackets?.length);
  if (!continuing && eq < 0) return;
  const stack = state.brackets || [];
  for (const [position, bracket] of brackets) {
    if (!continuing && position <= eq) continue;
    if (bracket === '[' || bracket === '{') stack.push(bracket);
    else if (stack.length) stack.pop();
  }
  state.brackets = stack;
}

export function analyze(lines: string[], cursor?: Position): Analysis {
  const state: ScanState = {};
  const fields = new Map<string, Set<string>>(), strings = new Map<string, Set<string>>();
  const scopes = new Map<string, Set<string>>(), literals: Analysis['literals'] = [];
  let section = '', array = '', entry = 0, nextEntry = 0;
  let context: EditingContext | undefined;
  function scope() {
    const id = JSON.stringify([section, entry]);
    if (!scopes.has(id)) scopes.set(id, new Set());
    return scopes.get(id)!;
  }
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i];
    const bom = i === 0 && raw.startsWith('\uFEFF') ? 1 : 0;
    const line = raw.slice(bom);
    if (i === cursor?.line) {
      const prefix = line.slice(0, Math.max(0, cursor.character - bom));
      const result = scan(prefix, { ...state });
      context = { ...result, section, used: scope(), offset: bom,
        complex: result.complex || Boolean(state.brackets?.length),
        inside: Boolean(result.mode || result.complex || state.mode || state.brackets?.length) };
    }
    const continuing = Boolean(state.brackets?.length);
    const wasMode = state.mode;
    const result = scan(line, state);
    updateContinuation(result, state);
    if (continuing || (result.complex && (wasMode || result.mode !== '"""' || result.eq < 0)) ||
        result.mode === '"') continue;
    const code = result.code.trim();
    if (code === '---' && array) {
      section = array; entry = ++nextEntry; continue;
    }
    const header = /^(\[\[)(.+)\]\]$|^\[(.+)\]$/.exec(code);
    if (header) {
      const path = parsePath(header[2] || header[3]);
      if (!path) continue;
      const next = displayPath(path);
      if (header[1]) { array = next; entry = ++nextEntry; }
      else if (!array || !next.startsWith(array + '.')) { array = ''; entry = 0; }
      section = next;
      if (!fields.has(section)) fields.set(section, new Set());
    } else if (result.eq >= 0) {
      const left = assignmentLeft(result.code.slice(0, result.eq));
      if (!left) continue;
      const key = displayPath(left.path);
      if (!fields.has(section)) fields.set(section, new Set());
      fields.get(section)!.add(key);
      if (i !== cursor?.line) scope().add(key);
      const value = result.code.slice(result.eq + 1).trim();
      if (value && value.length <= 128) literals.push({ section, key, value });
      if (/^"(?:\\.|[^"\\])*"$/.test(value)) {
        const id = JSON.stringify([section, key]);
        if (!strings.has(id)) strings.set(id, new Set());
        strings.get(id)!.add(value);
      }
    }
  }
  return { fields, strings, literals, context };
}

// Parser columns count Unicode scalars from one, VS Code offsets use UTF-16.
export function diagnosticOffsets(text: string, column: number, firstLine = false): [number, number] {
  let start = firstLine && text.startsWith('\uFEFF') ? 1 : 0;
  for (let col = 1; col < column && start < text.length; col++) {
    start += (text.codePointAt(start) ?? 0) > 0xffff ? 2 : 1;
  }
  return [start, Math.min(text.length, start + ((text.codePointAt(start) ?? 0) > 0xffff ? 2 : 1))];
}


