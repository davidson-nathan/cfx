export function executableError(error: unknown): string {
  const e = error as NodeJS.ErrnoException;
  const detail = error instanceof Error ? error.message : String(error);
  const reason = e?.code === 'ENOENT' ? 'The executable was not found.' :
    e?.code === 'EACCES' || e?.code === 'EPERM' ? 'The executable cannot be run with the current permissions.' :
    'The executable could not be started.';
  return 'Could not start CFX. ' + reason + ' Set cfx.executable to the full path of a working cfx executable, or install cfx on PATH. Details: ' + detail;
}

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export function operationGuidance(operation: string, detail: string): string {
  if (/limit exceeded|too many|out of range/i.test(detail))
    return 'Reduce the input size or query complexity, or use values within the supported range, then retry.';
  switch (operation) {
    case 'query': return 'Check the query expression and the input paths. Try . to select the whole document, then retry your query.';
    case 'set': return 'Check that the key path is valid and the value is a CFX literal, such as 8080 or "localhost".';
    case 'delete': return 'Check that the key path exists in the document and use quoted components for keys containing dots.';
    case 'merge': return 'Validate each input file and check for conflicting keys. If overwriting is intended, select Last value wins.';
    case 'conversion': return 'Validate the source document and check whether the target format supports its values.';
    case 'comparison': return 'Save both files and validate them before comparing again.';
    default: return 'Check the input and command options. Run CFX: Validate Document for syntax errors or CFX: Check CLI for installation problems.';
  }
}

export function readCliJson<T>(text: string, operation: string): T {
  try { return JSON.parse(text) as T; }
  catch { throw new Error('CFX returned an invalid response during ' + operation +
    '. Run CFX: Check CLI and point cfx.executable to a compatible CFX version.'); }
}
