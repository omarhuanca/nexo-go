//go:build darwin

package crypto

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os/exec"
)

const (
	keychainService = "com.auspac.nexo-agent"
	keychainAccount = "master-key"
)

func loadOrCreateMasterKeyImpl() ([]byte, error) {
	if key, err := keychainRead(); err == nil {
		return key, nil
	}

	key := make([]byte, MasterKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("crypto: generate master key: %w", err)
	}

	if err := keychainWrite(key); err != nil {
		return nil, err
	}
	return key, nil
}

func keychainRead() ([]byte, error) {
	cmd := exec.Command("security", "find-generic-password",
		"-s", keychainService,
		"-a", keychainAccount,
		"-w",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("crypto: keychain item not found: %w", err)
	}

	encoded := bytes.TrimSpace(out.Bytes())
	key, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		return nil, fmt.Errorf("crypto: corrupted keychain entry: %w", err)
	}
	return key, nil
}

func keychainWrite(key []byte) error {
	encoded := base64.StdEncoding.EncodeToString(key)

	cmd := exec.Command("security", "add-generic-password",
		"-s", keychainService,
		"-a", keychainAccount,
		"-w", encoded,
		"-U",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("crypto: failed to write keychain entry: %w (%s)", err, string(out))
	}
	return nil
}
