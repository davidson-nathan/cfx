// Compare formatter fixtures using the authoritative CFX parser.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	cfx "github.com/davidson-nathan/cfx/go"
)

func main() {
	var pairs [][2]string
	if err := json.NewDecoder(os.Stdin).Decode(&pairs); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for i, pair := range pairs {
		a, err := cfx.ParseBytes([]byte(pair[0]), cfx.Options{Mode: cfx.ModeCfx})
		if err != nil {
			fmt.Fprintf(os.Stderr, "fixture %d original: %v\n", i, err)
			os.Exit(1)
		}
		b, err := cfx.ParseBytes([]byte(pair[1]), cfx.Options{Mode: cfx.ModeCfx})
		if err != nil || !cfx.ConfigEqual(a, b) {
			fmt.Fprintf(os.Stderr, "fixture %d changed semantics: %v\n", i, err)
			os.Exit(1)
		}
	}
}
