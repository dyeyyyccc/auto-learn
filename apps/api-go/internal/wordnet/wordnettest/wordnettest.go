// Package wordnettest finds the WordNet database for tests.
package wordnettest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Dir returns a directory holding the WordNet files: WORDNET_DIR if set, then
// what `go run ./cmd/wordnet-fetch` downloads, then the copy pnpm installs for
// the TypeScript API. With none of them the test is skipped, except in CI,
// where a skipped dictionary test would be a hole nobody sees.
func Dir(t testing.TB) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	module := filepath.Join(filepath.Dir(here), "..", "..", "..")

	candidates := []string{os.Getenv("WORDNET_DIR"), filepath.Join(module, "wordnet")}
	installed, _ := filepath.Glob(filepath.Join(module, "..", "..",
		"node_modules", ".pnpm", "wordnet-db@*", "node_modules", "wordnet-db", "dict"))
	candidates = append(candidates, installed...)

	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "data.noun")); err == nil {
			return dir
		}
	}
	const hint = "no WordNet database: run `go run ./cmd/wordnet-fetch` in apps/api-go, or set WORDNET_DIR"
	if os.Getenv("CI") != "" {
		t.Fatal(hint)
	}
	t.Skip(hint)
	return ""
}
