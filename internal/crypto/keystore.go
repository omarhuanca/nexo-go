package crypto

import (
	"fmt"
	"os"
	"path/filepath"
)

const MasterKeySize = 32

func dataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("crypto: user config dir: %w", err)
	}
	dir := filepath.Join(base, "NexoAgent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("crypto: mkdir %s: %w", dir, err)
	}
	return dir, nil
}

func LoadOrCreateMasterKey() ([]byte, error) {
	return loadOrCreateMasterKeyImpl()
}
