// Package formatfixtures reads the shared byte-exact formatter test cases.
package formatfixtures

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Case struct {
	Name, Mode   string
	Source, Want []byte
}

// Read loads paired language sources and .expected.output files.
func Read(root string) ([]Case, error) {
	var cases []Case
	for _, mode := range []string{"conf", "ini", "cfx"} {
		dir := filepath.Join(root, mode)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		outputs := map[string]bool{}
		for _, entry := range entries {
			if entry.IsDir() {
				return nil, fmt.Errorf("unexpected directory %s", entry.Name())
			}
			if strings.HasSuffix(entry.Name(), ".expected.output") {
				outputs[strings.TrimSuffix(entry.Name(), ".expected.output")] = true
			}
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasSuffix(name, ".expected.output") {
				continue
			}
			if !strings.HasSuffix(name, "."+mode) {
				return nil, fmt.Errorf("unexpected fixture %s", name)
			}
			stem := strings.TrimSuffix(name, "."+mode)
			if !outputs[stem] {
				return nil, fmt.Errorf("missing output for %s", name)
			}
			source, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			want, err := os.ReadFile(filepath.Join(dir, stem+".expected.output"))
			if err != nil {
				return nil, err
			}
			cases = append(cases, Case{Name: mode + "/" + stem, Mode: mode, Source: source, Want: want})
			delete(outputs, stem)
		}
		if len(outputs) != 0 {
			return nil, fmt.Errorf("orphan expected output in %s", dir)
		}
	}
	return cases, nil
}
