package main

import (
	"bufio"
	"os"
	"strings"
)

// loadEnvFile reads KEY=value lines from a file into the environment, for
// local development: `cp .env.example .env`, fill in a key, run.
//
// A missing file is not an error, and that is the normal case on a host,
// where the dashboard sets the variables. Nothing already in the environment
// is overwritten, so what the host or the shell says always wins.
func loadEnvFile(path string) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	lines := bufio.NewScanner(file)
	for lines.Scan() {
		name, value, ok := parseEnvLine(lines.Text())
		if !ok {
			continue
		}
		if _, set := os.LookupEnv(name); !set {
			_ = os.Setenv(name, value)
		}
	}
}

// parseEnvLine reads one line. Blank lines, comments and anything without an
// "=" are skipped. A value may be quoted; unquoted, a trailing " # comment"
// is dropped.
func parseEnvLine(line string) (name, value string, ok bool) {
	line = strings.TrimSpace(line)
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	name, value, found := strings.Cut(line, "=")
	name = strings.TrimSpace(name)
	if !found || name == "" || strings.ContainsAny(name, " \t") {
		return "", "", false
	}

	value = strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') {
		if end := strings.IndexByte(value[1:], value[0]); end >= 0 {
			return name, value[1 : 1+end], true
		}
	}
	if at := strings.Index(value, " #"); at >= 0 {
		value = strings.TrimSpace(value[:at])
	}
	return name, value, true
}
