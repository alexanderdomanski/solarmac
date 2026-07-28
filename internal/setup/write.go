package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// File modes used by the wizard. The directory stays owner-only because it may hold a
// long-lived access token next to the configuration.
const (
	dirPerm    = 0o700
	configPerm = 0o644
	tokenPerm  = 0o600
)

// DefaultConfigPath returns ~/.solarmac/config.yaml.
func DefaultConfigPath() (string, error) {
	dir, err := defaultDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "config.yaml"), nil
}

// DefaultTokenPath returns ~/.solarmac/token, the place an entered token is stored.
func DefaultTokenPath() (string, error) {
	dir, err := defaultDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "token"), nil
}

// defaultDir returns ~/.solarmac.
func defaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}

	return filepath.Join(home, ".solarmac"), nil
}

// WriteConfig writes the rendered configuration, creating parent directories as needed.
// An existing file is left untouched unless force is set, so a mistyped answer in the
// wizard cannot destroy a working configuration.
func WriteConfig(path, content string, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists; pass --force to overwrite it", path)
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}

	if err := os.WriteFile(path, []byte(content), configPerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}

// WriteToken stores an access token in its own file with owner-only permissions.
// Permissions are applied explicitly because os.WriteFile leaves an existing file's
// mode alone, which would silently keep a token world readable.
func WriteToken(path, token string) error {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return fmt.Errorf("refusing to write an empty token to %s", path)
	}

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}

	if err := os.WriteFile(path, []byte(trimmed+"\n"), tokenPerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	if err := os.Chmod(path, tokenPerm); err != nil {
		return fmt.Errorf("restrict permissions of %s: %w", path, err)
	}

	return nil
}

// MaskToken renders a token for display, keeping only its first and last few characters.
// The wizard shows a configuration preview, and a token has no business being in it.
func MaskToken(token string) string {
	const keep = 4

	if token == "" {
		return ""
	}
	if len(token) <= 2*keep {
		return strings.Repeat("*", len(token))
	}

	return token[:keep] + "…" + token[len(token)-keep:]
}
