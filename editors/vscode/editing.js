'use strict';

// This scanner supplies editing hints only. The CFX parser decides validity.
function scan(line, state = {}) {
  let eq = -1, comment = line.length, complex = Boolean(state.mode);
  const brackets = [];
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

function decodeStringContent(raw, partial = false) {
  const escapes = { '"': '"', '\\': '\\', b: '\b', f: '\f', n: '\n', r: '\r', t: '\t' };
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

function decodeKey(token) {
  if (token[0] !== '"') return token;
  const value = decodeStringContent(token.slice(1, -1));
  return value && !/[\u0000-\u001f\u007f-\u009f]/u.test(value) ? value : null;
}

function parsePath(source) {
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

function displayPath(parts) {
  return parts.map(p => /^[A-Za-z_-][A-Za-z0-9_-]*$/.test(p) ? p : JSON.stringify(p)).join('.');
}

function assignmentLeft(left) {
  const assertion = /:\s*([A-Za-z]+)\s*$/.exec(left);
  const path = parsePath(assertion ? left.slice(0, assertion.index).trim() : left.trim());
  return path && displayPath(path) !== '---' ? { path, type: assertion?.[1].toLowerCase() } : null;
}

function updateContinuation({ eq, brackets }, state) {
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

// Only adjust whitespace around a complete, single-line assignment.
function formatLine(line, state) {
  const bom = line.startsWith('\uFEFF') ? '\uFEFF' : '';
  const body = line.slice(bom.length);
  const continuing = Boolean(state.brackets?.length);
  const { eq, code, mode, complex, brackets } = scan(body, state);
  updateContinuation({ eq, brackets }, state);
  if (continuing || complex || mode === '"' || mode === '"""' || eq < 0 ||
      !assignmentLeft(code.slice(0, eq))) return line;
  const right = code.slice(eq + 1);
  if (!right.trim() || !completeValue(right.trim())) return line;
  const left = code.slice(0, eq);
  return bom + left.trimEnd() + ' = ' + right.trimStart() + body.slice(code.length);
}

function completeValue(value) {
  const state = {};
  const result = scan(value, state);
  if (result.mode || result.complex || result.code.length !== value.length) return false;
  const stack = [];
  for (let i = 0; i < value.length; i++) {
    if (value[i] === '"') {
      for (i++; i < value.length; i++) {
        if (value[i] === '\\') i++;
        else if (value[i] === '"') break;
      }
    } else if (value[i] === '[' || value[i] === '{') stack.push(value[i] === '[' ? ']' : '}');
    else if (value[i] === ']' || value[i] === '}') {
      if (stack.pop() !== value[i]) return false;
    }
  }
  return stack.length === 0;
}

function formatEdits(text) {
  const state = {};
  const edits = [];
  const lines = /[^\r\n]+|\r\n|[\r\n]/g;
  let match;
  while ((match = lines.exec(text))) {
    if (/^[\r\n]/.test(match[0])) continue;
    const formatted = formatLine(match[0], state);
    if (formatted !== match[0]) {
      let start = 0, end = match[0].length, tail = formatted.length;
      while (start < end && start < tail && match[0][start] === formatted[start]) start++;
      while (end > start && tail > start && match[0][end - 1] === formatted[tail - 1]) { end--; tail--; }
      edits.push({ start: match.index + start, end: match.index + end, text: formatted.slice(start, tail) });
    }
  }
  return edits;
}

function formatText(text) {
  const edits = formatEdits(text);
  for (let i = edits.length - 1; i >= 0; i--) {
    const { start, end, text: replacement } = edits[i];
    text = text.slice(0, start) + replacement + text.slice(end);
  }
  return text;
}

function analyze(lines, cursor) {
  const state = {}, fields = new Map(), strings = new Map(), scopes = new Map(), literals = [];
  let section = '', array = '', entry = 0, nextEntry = 0, context;
  function scope() {
    const id = JSON.stringify([section, entry]);
    if (!scopes.has(id)) scopes.set(id, new Set());
    return scopes.get(id);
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
      fields.get(section).add(key);
      if (i !== cursor?.line) scope().add(key);
      const value = result.code.slice(result.eq + 1).trim();
      if (value && value.length <= 128) literals.push({ section, key, value });
      if (/^"(?:\\.|[^"\\])*"$/.test(value)) {
        const id = JSON.stringify([section, key]);
        if (!strings.has(id)) strings.set(id, new Set());
        strings.get(id).add(value);
      }
    }
  }
  return { fields, strings, literals, context };
}

// Parser columns count Unicode scalars from one, VS Code offsets use UTF-16.
function diagnosticOffsets(text, column, firstLine = false) {
  let start = firstLine && text.startsWith('\uFEFF') ? 1 : 0;
  for (let col = 1; col < column && start < text.length; col++) {
    start += text.codePointAt(start) > 0xffff ? 2 : 1;
  }
  return [start, Math.min(text.length, start + (text.codePointAt(start) > 0xffff ? 2 : 1))];
}

module.exports = { scan, analyze, formatText, formatEdits, diagnosticOffsets, parsePath, displayPath,
  assignmentLeft, decodeStringContent };
