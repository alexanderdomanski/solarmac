package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteConfigCreatesFileAndDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.yaml")

	if err := WriteConfig(path, "update_time_s: 10\n", false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}
	if string(content) != "update_time_s: 10\n" {
		t.Errorf("content = %q", content)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("config permissions = %o, want 644", perm)
	}

	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	// The directory may hold a token file, so it must not be world readable.
	if perm := dir.Mode().Perm(); perm != 0o700 {
		t.Errorf("directory permissions = %o, want 700", perm)
	}
}

func TestWriteConfigRefusesToOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := WriteConfig(path, "replacement", false)
	if err == nil {
		t.Fatal("expected an error when the config already exists")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error = %q, want it to name the flag that allows overwriting", err)
	}

	content, _ := os.ReadFile(path)
	if string(content) != "original" {
		t.Errorf("existing config was modified: %q", content)
	}
}

func TestWriteConfigOverwritesWithForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := WriteConfig(path, "replacement", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	content, _ := os.ReadFile(path)
	if string(content) != "replacement" {
		t.Errorf("content = %q, want replacement", content)
	}
}

func TestWriteTokenUsesRestrictivePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "token")

	if err := WriteToken(path, "  secret-token\n"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("token was not written: %v", err)
	}
	if string(content) != "secret-token\n" {
		t.Errorf("content = %q, want the trimmed token with a trailing newline", content)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("token permissions = %o, want 600", perm)
	}
}

func TestWriteTokenTightensExistingPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := WriteToken(path, "new"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("token permissions = %o, want 600 even for an existing file", perm)
	}
}

func TestWriteTokenRejectsEmptyToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")

	if err := WriteToken(path, "   "); err == nil {
		t.Error("expected an error for an empty token")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("no file should be created for an empty token")
	}
}

func TestDefaultPathsFollowXDG(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)

	configPath, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(base, "solarmac", "config.yaml"); configPath != want {
		t.Errorf("DefaultConfigPath() = %q, want %q", configPath, want)
	}

	tokenPath, err := DefaultTokenPath()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(base, "solarmac", "token"); tokenPath != want {
		t.Errorf("DefaultTokenPath() = %q, want %q", tokenPath, want)
	}
}

func TestDefaultPathsFallBackToDotConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	configPath, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(home, ".config", "solarmac", "config.yaml"); configPath != want {
		t.Errorf("DefaultConfigPath() = %q, want %q", configPath, want)
	}
}

func TestMaskToken(t *testing.T) {
	tests := []struct {
		token string
		want  string
	}{
		{"", ""},
		{"short", "*****"},
		{"eyJhbGciOiJIUzI1NiJ9.payload.signature", "eyJh…ture"},
	}

	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			got := MaskToken(tt.token)
			if got != tt.want {
				t.Errorf("MaskToken(%q) = %q, want %q", tt.token, got, tt.want)
			}
			if strings.Contains(got, "payload") {
				t.Error("a masked token must not reveal its middle")
			}
		})
	}
}
