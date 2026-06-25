package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/auspac/nexo-agent/internal/crypto"
)

type Config struct {
	OrganizationID string `json:"organization_id"`
	NexoURL        string `json:"nexo_url"`
	AgentToken     string `json:"agent_token"`
}

type RemoteConfig struct {
	ReverbAppKey   string `json:"reverb_app_key"`
	ReverbHost     string `json:"reverb_host"`
	ReverbPort     int    `json:"reverb_port"`
	ReverbScheme   string `json:"reverb_scheme"`
	OrganizationID int    `json:"organization_id"`
}

func configPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: user config dir: %w", err)
	}
	dir := filepath.Join(base, "NexoAgent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("config: mkdir: %w", err)
	}
	return filepath.Join(dir, "config.enc"), nil
}

func Load(masterKey []byte) (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: not found — run 'nexo-agent setup' first: %w", err)
	}
	plain, err := crypto.DecryptGCM(masterKey, sealed)
	if err != nil {
		return nil, fmt.Errorf("config: decrypt: %w", err)
	}
	var c Config
	if err := json.Unmarshal(plain, &c); err != nil {
		return nil, fmt.Errorf("config: parse: %w", err)
	}
	return &c, nil
}

func Save(masterKey []byte, cfg *Config) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}
	sealed, err := crypto.EncryptGCM(masterKey, data)
	if err != nil {
		return fmt.Errorf("config: encrypt: %w", err)
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, sealed, 0o600)
}
