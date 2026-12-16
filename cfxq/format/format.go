// Package format formats source trivia while preserving configuration semantics.
package format

import (
	"bytes"
	"fmt"

	cfx "github.com/nathansandev/cfx/go"
)

// Format accepts UTF-8 source and a concrete mode in opts. It normalizes
// spacing around single-line assignment operators. Other layout is retained.
// Parser and output limits in opts apply. Errors return no output.
func Format(source []byte, opts cfx.Options) ([]byte, error) {
	doc, err := cfx.ParseSyntaxBytes(source, opts)
	if err != nil {
		return nil, err
	}
	tokens := doc.Tokens()
	var output bytes.Buffer
	cursor, ti := 0, 0
	for _, node := range doc.Nodes() {
		if node.Kind != cfx.SyntaxNodeAssignment {
			continue
		}
		// Multiline assignments and their contents are deliberately untouched.
		text := source[node.Start:node.End]
		text = bytes.TrimSuffix(text, []byte("\n"))
		text = bytes.TrimSuffix(text, []byte("\r"))
		if bytes.ContainsAny(text, "\r\n") {
			continue
		}
		for ti < len(tokens) && tokens[ti].Start < node.Start {
			ti++
		}
		for ti < len(tokens) && tokens[ti].Start < node.End {
			t := tokens[ti]
			ti++
			// The line-language lexer may group the operator with a bare key.
			if opts.Mode != cfx.ModeCfx && t.Kind == cfx.SyntaxTokenBareKey {
				if i := bytes.IndexByte([]byte(t.Text), '='); i >= 0 {
					t.Start += i
					t.End = t.Start + 1
					t.Kind, t.Text = cfx.SyntaxTokenPunctuation, "="
				}
			}
			if t.Kind != cfx.SyntaxTokenPunctuation || t.Text != "=" {
				continue
			}
			left, right := t.Start, t.End
			for left > node.Start && (source[left-1] == ' ' || source[left-1] == '\t') {
				left--
			}
			for right < node.Start+len(text) && (source[right] == ' ' || source[right] == '\t') {
				right++
			}
			if right >= node.Start+len(text) || left <= node.Start {
				break
			}
			output.Write(source[cursor:left])
			output.WriteString(" = ")
			cursor = right
			break
		}
	}
	output.Write(source[cursor:])
	if opts.MaxOutputBytes > 0 && int64(output.Len()) > opts.MaxOutputBytes {
		return nil, fmt.Errorf("formatted output exceeds limit of %d bytes", opts.MaxOutputBytes)
	}
	formatted := output.Bytes()
	check, err := cfx.ParseSyntaxBytes(formatted, opts)
	if err != nil {
		return nil, fmt.Errorf("verify formatted source: %w", err)
	}
	if !cfx.ConfigEqual(doc.Values(), check.Values()) {
		return nil, fmt.Errorf("formatted source changes configuration values or assertions")
	}
	return formatted, nil
}
