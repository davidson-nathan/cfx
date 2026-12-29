import type { Position } from './editing';

type CompletionKind = 'Value' | 'Module' | 'TypeParameter' | 'Constant' | 'Snippet' | 'Field';
export interface Completion {
  label: string; kind: CompletionKind; detail: string; start: number; end: number;
  snippet?: string; sortText?: string; filterText?: string;
}


import { analyze, scan, parsePath, displayPath, decodeStringContent } from './editing';
import { valueKind } from './structure';

const types = ['string', 'int', 'float', 'bool', 'number', 'null', 'array', 'table'];
const commonKeys = ['name', 'enabled', 'host', 'port', 'path', 'timeout', 'retries', 'environment', 'log_level', 'features'];

// Read complete components and the unfinished final component of a path.
export function pathPrefix(source: string): string[] | null {
  const parts = [];
  let i = 0;
  while (true) {
    while (/[ \t]/.test(source[i] || '')) i++;
    if (i === source.length) return [...parts, ''];
    let part;
    if (source[i] === '"') {
      const start = ++i;
      while (i < source.length && source[i] !== '"') {
        if (source[i] === '\\') i++;
        i++;
      }
      const closed = i < source.length;
      part = decodeStringContent(source.slice(start, i), !closed);
      if (part === null) return null;
      if (closed) i++;
    } else {
      const word = /^[A-Za-z_-][A-Za-z0-9_-]*/.exec(source.slice(i));
      if (!word) return null;
      part = word[0];
      i += part.length;
    }
    parts.push(part);
    while (/[ \t]/.test(source[i] || '')) i++;
    if (i >= source.length) return parts;
    if (source[i++] !== '.') return null;
  }
}

export function matchesPath(path: string, parts: string[] | null) {
  const candidate = parsePath(path);
  return candidate && parts && candidate.length >= parts.length && parts.every((part, i) => {
    const actual = candidate[i].toLowerCase(), expected = part.toLowerCase();
    return i === parts.length - 1 ? actual.startsWith(expected) : actual === expected;
  });
}

export function numericKind(value: string): 'int' | 'float' | null {
  if (!/^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(value)) return null;
  if (/[.eE]/.test(value)) {
    const number = Number(value);
    const underflow = number === 0 && /[1-9]/.test(value.split(/[eE]/)[0]);
    return Number.isFinite(number) && !underflow ? 'float' : null;
  }
  const n = BigInt(value);
  return n >= -(1n << 63n) && n < (1n << 63n) ? 'int' : null;
}

export function acceptsNumber(type: string | undefined, value: string, kind: ReturnType<typeof numericKind>) {
  if (!kind) return false;
  if (!type || type === 'number' || type === kind) return true;
  return type === 'float' && kind === 'int' && BigInt(Number(value)) === BigInt(value);
}

// Return the quoted token around the cursor, including an existing closing quote.
export function quotedValue(line: string, start: number, cursor: number) {
  while (/[ \t]/.test(line[start] || '')) start++;
  if (line[start] !== '"' || line.startsWith('"""', start) || cursor <= start) return null;
  let end = start + 1;
  for (; end < line.length; end++) {
    if (line[end] === '\\') end++;
    else if (line[end] === '"') break;
  }
  if (cursor > end + (end < line.length ? 1 : 0)) return null;
  const typedEnd = Math.min(cursor, end);
  return { start, end: end < line.length ? end + 1 : cursor, typed: line.slice(start + 1, typedEnd) };
}

export function documentStringValues(strings: Map<string, Set<string>>, section: string, key: string): Map<string, number> {
  const preferred = JSON.stringify([section, key]);
  const values = new Map<string, number>();
  for (const [id, entries] of strings) {
    const [, field] = JSON.parse(id);
    const rank = id === preferred ? 0 : field === key ? 1 : 2;
    for (const value of entries) {
      if (decodeStringContent(value.slice(1, -1)) === null) continue;
      if (!values.has(value) || rank < values.get(value)!) values.set(value, rank);
    }
  }
  return values;
}

export function completions(lines: string[], position: Position, history: Map<string, string[]> = new Map()): Completion[] {
  const { fields, strings, literals, context } = analyze(lines, position);
  if (!context) return [];
  const { code, section, used, eq, offset } = context;
  const line = lines[position.line];
  const prefix = line.slice(offset, position.character);
  const items: Completion[] = [];
  function add(label: string, kind: CompletionKind, detail: string, start: number, end: number, snippet?: string, sortText?: string): Completion {
    const item = { label, kind, detail, start: start + offset, end: end + offset, snippet, sortText };
    items.push(item);
    return item;
  }
  // Strings are editable values only after an assignment. Never suggest in
  // comments, multiline strings, or continued arrays.
  if (eq >= 0 && !context.complex && (context.mode === '"' || !context.inside)) {
    const quoted = quotedValue(line.slice(offset), eq + 1, position.character - offset);
    if (quoted) {
      const left = code.slice(0, eq).trim();
      const assertion = /:\s*([A-Za-z]+)$/.exec(left);
      const type = assertion?.[1].toLowerCase();
      const parts = parsePath(left.slice(0, assertion?.index ?? left.length).trim());
      if (!parts || (type && type !== 'string')) return [];
      const key = displayPath(parts);
      const values = documentStringValues(strings, section, key);
      const typed = decodeStringContent(quoted.typed, true);
      if (typed === null) return [];
      for (const [value, rank] of values) {
        const body = decodeStringContent(value.slice(1, -1));
        if (body !== null && body.toLowerCase().startsWith(typed.toLowerCase()) &&
            (body !== typed || value.slice(1, -1) !== quoted.typed)) {
          const item = add(value, 'Value', 'String used in this document', quoted.start, quoted.end, undefined, String(rank) + value);
          item.filterText = '"' + quoted.typed + '" ' + value;
        }
      }
      return items;
    }
  }
  // Quoted components are editable in key and header positions.
  const header = /^\s*\[\[?\s*(.*)$/.exec(prefix);
  const keyPrefix = /^\s*(?:[\w.-]|"(?:\\.|[^"\\])*"|[ \t])*?(?::\s*[A-Za-z]*)?$/.test(prefix);
  const quotedKey = context.mode === '"' && pathPrefix(prefix.trimStart()) !== null;
  if (context.inside && (context.mode !== '"' || context.complex || (!quotedKey && !header))) return [];
  if (header && eq < 0) {
    const start = prefix.length - header[1].length;
    const rest = scan(line.slice(offset + start));
    const close = rest.brackets.find(([, bracket]) => bracket === ']');
    const end = Math.max(position.character, close ? offset + start + close[0] :
      rest.mode === '"' ? position.character : offset + start + rest.code.length);
    const parts = pathPrefix(header[1].trim());
    for (const name of new Set([...fields.keys(), ...history.keys()])) {
      if (name && matchesPath(name, parts)) {
        add(name, 'Module', 'CFX section', start, end - offset).filterText = header[1] + ' ' + name;
      }
    }
  } else if (eq < 0 && /:\s*[A-Za-z]*$/.test(code) && !context.inside) {
    const start = prefix.search(/[A-Za-z]*$/);
    let end = position.character;
    while (/[A-Za-z]/.test(line[end] || '')) end++;
    for (const type of types) if (type.startsWith(prefix.slice(start).toLowerCase())) {
      add(type, 'TypeParameter', 'CFX type assertion', start, end - offset);
    }
  } else if (eq >= 0 && !context.inside) {
    const value = code.slice(eq + 1);
    if (!/^\s*[\w.+-]*$/.test(value)) return [];
    const start = eq + 1 + (value.match(/^\s*/)?.[0].length || 0);
    let end = position.character;
    // Include a value after whitespace when the cursor is just before it.
    let next = end;
    while (/[ \t]/.test(line[next] || '')) next++;
    if (/[\w.+-]/.test(line[next] || '')) end = next;
    while (/[\w.+-]/.test(line[end] || '')) end++;
    const left = code.slice(0, eq).trim();
    const assertion = /:\s*([A-Za-z]+)$/.exec(left);
    const type = assertion?.[1].toLowerCase();
    const keyParts = parsePath(left.slice(0, assertion?.index ?? left.length).trim());
    if (!keyParts || (type && !types.includes(type))) return [];
    const key = displayPath(keyParts);
    const inferred = new Set(literals.filter(e => e.section === section && e.key === key && e.value !== value.trim())
      .map(e => valueKind(e.value)).filter(Boolean));
    const preferred = !type && inferred.size === 1 ? [...inferred][0] : undefined;
    const literal = (label: string, detail: string) => add(label, 'Constant', detail, start, end - offset);
    if (!type || type === 'bool') { literal('true', 'Boolean'); literal('false', 'Boolean'); }
    if (!type || type === 'null') literal('null', 'Null');
    if (!type || type === 'string') {
      for (const [value, rank] of documentStringValues(strings, section, key)) {
        add(value, 'Value', 'String used in this document', start, end - offset, undefined, String(rank) + value);
      }
    }
    const numbers = new Map<string, number>();
    for (const entry of literals) {
      const kind = numericKind(entry.value);
      if (!acceptsNumber(type, entry.value, kind)) continue;
      const rank = entry.section === section && entry.key === key ? 0 : entry.key === key ? 1 : 2;
      if (!numbers.has(entry.value) || rank < numbers.get(entry.value)!) numbers.set(entry.value, rank);
    }
    for (const [value, rank] of numbers) {
      add(value, 'Value', 'Number used in this document', start, end - offset, undefined, String(rank) + value);
    }
    for (const [name, label, snippet] of [
      ['string', '""', '"$1"'], ['int', '0'], ['float', '0.0'],
      ['array', '[]', '[$1]'], ['table', '{}', '{ $1 = "$2" }']
    ]) {
      if (!type || type === name || (type === 'number' && ['int', 'float'].includes(name))) {
        add(label, 'Snippet', 'CFX ' + name, start, end - offset, snippet);
      }
    }
    if (preferred) {
      for (const item of items) {
        const kind = item.kind === 'Snippet' ? item.detail.replace('CFX ', '') : valueKind(item.label);
        item.sortText = (kind === preferred ? '0' : '1') + (item.sortText || item.label);
      }
    }
  } else if ((keyPrefix || quotedKey) && (!context.inside || quotedKey)) {
    const start = prefix.search(/\S/);
    const keyStart = start < 0 ? prefix.length : start;
    const typed = prefix.slice(keyStart);
    const full = scan(line.slice(offset));
    let end = offset + Math.min(...[full.colon, full.eq, full.code.length].filter(n => n >= 0));
    if (full.mode === '"') end = position.character;
    end = Math.max(end, position.character);
    while (end > position.character && /[ \t]/.test(line[end - 1])) end--;
    const local = fields.get(section) || new Set();
    const documentKeys = new Set([...fields.values()].flatMap(keys => [...keys]));
    const workspaceKeys = new Set([...(history.get(section) || []), ...[...history.values()].flat()]);
    const known = new Set([...local, ...documentKeys, ...workspaceKeys]);
    const parts = pathPrefix(typed);
    for (const key of new Set([...known, ...commonKeys])) {
      if ((!typed && used.has(key)) || !matchesPath(key, parts)) continue;
      const rank = local.has(key) ? 0 : documentKeys.has(key) ? 1 : workspaceKeys.has(key) ? 2 : 3;
      const item = add(key, 'Field', rank < 3 ? 'Known field' : 'Common key',
        keyStart, end - offset, undefined, String(rank) + key);
      if (typed) item.filterText = typed + ' ' + key;
    }
  }
  return items;
}


