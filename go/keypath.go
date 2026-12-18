package cfx

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseKeyPath splits a user-supplied key path into components and indexes.
// The result is accepted directly by the decoded-component methods of
// SyntaxDocument, such as ReplaceScalarPath, InsertAssignmentPath, and
// RemoveAssignmentPath.
//
// The grammar is:
//
//   - Components are separated by ".".
//   - An array index is the suffix "[N]" of an unquoted component. N is a
//     non-negative decimal integer without leading zeros that fits in an int.
//     One component may carry several indexes, as in grid[0][1].
//   - An unquoted component may contain any character except `.`, `[`, and
//     `\`, but like a key in the document grammar it must not contain control
//     characters or invalid UTF-8. The three separators are written as the
//     escapes `\.`, `\[`, and `\\`. Any other escape is an error, as is a
//     backslash at the end of the path.
//   - A component may instead be a quoted key, which is a whole component
//     written as "..." (a."b.c".d). Inside it, `\"` is a quote and `\\` is a
//     backslash; any other escape is an error. A quoted key must be the last
//     component or be followed by "." and cannot carry an index. Like a key in
//     the document grammar, it must not be empty and must not contain control
//     characters or invalid UTF-8.
//   - A quote that does not begin a component and a "]" that does not close
//     an index are literal characters.
//   - The path must not be empty and must begin with a component rather than
//     an index. A component must not be empty, so a leading, trailing, or
//     doubled "." is an error, as is an empty "[]". A NUL byte is rejected
//     because the decoded path form reserves it for indexes.
//
// Keys are returned decoded, and each index is returned as its own element in
// the form SplitPath uses.
//
// A failure is an *Error with Category ErrorCategoryUnexpectedToken. Its
// Offset, also returned by Pos, is the zero-based byte offset of the offending
// character: where the grammar failed (len(path) at the end of the path), the
// backslash of an invalid escape, the first digit of an invalid index, or the
// opening delimiter of an unterminated quoted key or index. Error() includes
// the offset, and the message never quotes the path.
func ParseKeyPath(path string) ([]string, error) {
	if path == "" {
		return nil, keyPathError(0, "key path must not be empty")
	}
	parts := make([]string, 0, 4)
	for pos := 0; ; {
		if pos == len(path) || path[pos] == '.' {
			return nil, keyPathError(pos, "empty key component")
		}
		quoted := path[pos] == '"'
		if !quoted && path[pos] == '[' {
			if pos == 0 {
				return nil, keyPathError(0, "key path must start with a key component, not an array index")
			}
			return nil, keyPathError(pos, "empty key component")
		}
		var component string
		var err error
		if quoted {
			component, pos, err = parseQuotedKeyComponent(path, pos)
		} else {
			component, pos, err = parseUnquotedKeyComponent(path, pos)
		}
		if err != nil {
			return nil, err
		}
		parts = append(parts, component)
		for !quoted && pos < len(path) && path[pos] == '[' {
			var index string
			index, pos, err = parseKeyPathIndex(path, pos)
			if err != nil {
				return nil, err
			}
			parts = append(parts, index)
		}
		if pos == len(path) {
			return parts, nil
		}
		switch {
		case path[pos] == '.':
			pos++
		case quoted && path[pos] == '[':
			return nil, keyPathError(pos, "a quoted key cannot be followed by an array index")
		case quoted:
			return nil, keyPathError(pos, "expected '.' or the end of the key path after a quoted key")
		default:
			return nil, keyPathError(pos, "expected '.' or an array index after ']'")
		}
	}
}

// parseUnquotedKeyComponent consumes the unquoted component that starts at
// pos and returns its decoded text and the position that follows it.
func parseUnquotedKeyComponent(path string, pos int) (string, int, error) {
	start := pos
	// copyStart is the first byte not yet copied. It equals start until an
	// escape is found, which lets a component without escapes alias path.
	copyStart := pos
	var b strings.Builder
	for pos < len(path) && path[pos] != '.' && path[pos] != '[' {
		c := path[pos]
		if c != '\\' {
			if c == 0 {
				return "", 0, keyPathError(pos, "NUL byte in key path")
			}
			r, size := utf8.DecodeRuneInString(path[pos:])
			if r == utf8.RuneError && size == 1 {
				return "", 0, keyPathError(pos, "invalid UTF-8 encoding")
			}
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				return "", 0, keyPathError(pos, "control character in unquoted key")
			}
			pos += size
			continue
		}
		if pos+1 == len(path) {
			return "", 0, keyPathError(pos, "trailing backslash")
		}
		escaped := path[pos+1]
		if escaped != '.' && escaped != '\\' && escaped != '[' {
			return "", 0, keyPathError(pos, "invalid escape sequence")
		}
		b.WriteString(path[copyStart:pos])
		b.WriteByte(escaped)
		pos += 2
		copyStart = pos
	}
	if copyStart == start {
		return path[start:pos], pos, nil
	}
	b.WriteString(path[copyStart:pos])
	return b.String(), pos, nil
}

// parseQuotedKeyComponent consumes the quoted key whose opening quote is at
// pos and returns its decoded text and the position that follows it. The key
// follows the document key grammar: it is non-empty and contains neither
// control characters nor invalid UTF-8.
func parseQuotedKeyComponent(path string, pos int) (string, int, error) {
	open := pos
	pos++
	var b strings.Builder
	for pos < len(path) {
		c := path[pos]
		switch c {
		case '"':
			if b.Len() == 0 {
				return "", 0, keyPathError(open, "quoted key must not be empty")
			}
			return b.String(), pos + 1, nil
		case '\\':
			if pos+1 == len(path) {
				return "", 0, keyPathError(pos, "trailing backslash")
			}
			if escaped := path[pos+1]; escaped != '"' && escaped != '\\' {
				return "", 0, keyPathError(pos, "invalid escape sequence")
			}
			b.WriteByte(path[pos+1])
			pos += 2
		case 0:
			return "", 0, keyPathError(pos, "NUL byte in key path")
		default:
			r, size := utf8.DecodeRuneInString(path[pos:])
			if r == utf8.RuneError && size == 1 {
				return "", 0, keyPathError(pos, "invalid UTF-8 encoding")
			}
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				return "", 0, keyPathError(pos, "control character in quoted key")
			}
			b.WriteString(path[pos : pos+size])
			pos += size
		}
	}
	return "", 0, keyPathError(open, "unterminated quoted key")
}

// parseKeyPathIndex consumes the array index whose opening bracket is at pos
// and returns its encoded path element and the position that follows it.
func parseKeyPathIndex(path string, pos int) (string, int, error) {
	open := pos
	pos++
	digitsStart := pos
	for pos < len(path) && isDigit(path[pos]) {
		pos++
	}
	digits := path[digitsStart:pos]
	if len(digits) > 1 && digits[0] == '0' {
		return "", 0, keyPathError(digitsStart, "array index must not have leading zeros")
	}
	if pos == len(path) {
		return "", 0, keyPathError(open, "unterminated array index")
	}
	if path[pos] != ']' {
		if len(digits) == 0 {
			return "", 0, keyPathError(pos, "expected a digit in array index")
		}
		return "", 0, keyPathError(pos, "expected ']' to close array index")
	}
	if len(digits) == 0 {
		return "", 0, keyPathError(pos, "empty array index")
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > int64(math.MaxInt) {
		return "", 0, keyPathError(digitsStart, "array index is too large")
	}
	return makeIndexPathPart(int(n)), pos + 1, nil
}

// keyPathError reports the rule violated at the given zero-based byte offset.
func keyPathError(pos int, reason string) error {
	return NewPositionError(ErrorCategoryUnexpectedToken, "", pos, 0, 0,
		fmt.Sprintf("invalid key path at byte offset %d: %s", pos, reason))
}
