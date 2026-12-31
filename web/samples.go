//go:build ignore

// Run at build time alongside core/rules.go. Only these exact examples may
// appear while the rest of the offline page is still downloading.
package main

import (
	"encoding/json"
	"os"
)

func main() {
	list := os.Args[1]
	domains, err := parseDomains([]byte(list))
	if err != nil {
		panic(err)
	}
	zones := withCustom(domains)
	cases := map[string][]decision{}
	for _, host := range os.Args[2:] {
		// The index is the 3 switch bits followed by down and explicit.
		for i := 0; i < 32; i++ {
			d, err := previewDecision(zones, host, byte(i&7), i&8 != 0, i&16 != 0)
			if err != nil {
				panic(err)
			}
			cases[host] = append(cases[host], d)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"list": list, "cases": cases,
	}); err != nil {
		panic(err)
	}
}
