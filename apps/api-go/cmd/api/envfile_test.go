package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseEnvLine(t *testing.T) {
	cases := []struct {
		line, name, value string
		ok                bool
	}{
		{"OPENAI_API_KEY=sk-abc", "OPENAI_API_KEY", "sk-abc", true},
		{"  PORT = 3001  ", "PORT", "3001", true},
		{"OLLAMA_MODEL=", "OLLAMA_MODEL", "", true},
		{`AUTH_EMAIL_FROM="auto-learn <a@b.c>"`, "AUTH_EMAIL_FROM", "auto-learn <a@b.c>", true},
		{"SECRET='a # b'", "SECRET", "a # b", true},
		{"WEB_ORIGIN=http://localhost:3000 # the web app", "WEB_ORIGIN", "http://localhost:3000", true},
		{"URL=http://x/#anchor", "URL", "http://x/#anchor", true},
		{"export REQUIRE_SIGN_IN=true", "REQUIRE_SIGN_IN", "true", true},
		{"# a comment", "", "", false},
		{"", "", "", false},
		{"not a setting", "", "", false},
		{"=nameless", "", "", false},
	}
	for _, c := range cases {
		name, value, ok := parseEnvLine(c.line)
		if name != c.name || value != c.value || ok != c.ok {
			t.Errorf("parseEnvLine(%q) = %q, %q, %v; want %q, %q, %v", c.line, name, value, ok, c.name, c.value, c.ok)
		}
	}
}

func TestLoadEnvFileNeverOverridesTheEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("ENVFILE_TEST_SET=from-file\nENVFILE_TEST_NEW=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENVFILE_TEST_SET", "from-shell")
	t.Setenv("ENVFILE_TEST_NEW", "")
	os.Unsetenv("ENVFILE_TEST_NEW")

	loadEnvFile(path)
	loadEnvFile(filepath.Join(t.TempDir(), "absent"))

	if got := os.Getenv("ENVFILE_TEST_SET"); got != "from-shell" {
		t.Errorf("a set variable became %q", got)
	}
	if got := os.Getenv("ENVFILE_TEST_NEW"); got != "from-file" {
		t.Errorf("an unset variable is %q, want the file's value", got)
	}
}
