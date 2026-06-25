//go:build !windows && !darwin

package crypto

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
)

func loadOrCreateMasterKeyImpl() ([]byte, error) {
	dir, err := dataDir()
	if err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dir, "master.key")

	if data, err := os.ReadFile(keyPath); err == nil && len(data) == MasterKeySize {
		return data, nil
	}

	key := make([]byte, MasterKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("crypto: generate master key: %w", err)
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return nil, fmt.Errorf("crypto: persist master key: %w", err)
	}
	return key, nil
}
