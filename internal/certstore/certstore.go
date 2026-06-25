package certstore

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/auspac/nexo-agent/internal/crypto"
	"golang.org/x/crypto/pkcs12"
)

type Store struct {
	dir       string
	masterKey []byte
}

func Open() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("certstore: user config dir: %w", err)
	}
	dir := filepath.Join(base, "NexoAgent", "certs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("certstore: mkdir: %w", err)
	}

	key, err := crypto.LoadOrCreateMasterKey()
	if err != nil {
		return nil, fmt.Errorf("certstore: master key: %w", err)
	}

	return &Store{dir: dir, masterKey: key}, nil
}

type record struct {
	PfxBytes []byte `json:"pfx"`
	Password string `json:"password"`
}

func (s *Store) path(organizationID string) string {
	safe := filepath.Base(organizationID)
	return filepath.Join(s.dir, safe+".pfx.enc")
}

func (s *Store) Save(organizationID string, pfxBytes []byte, password string) error {
	toStore := pfxBytes
	if _, _, err := ParsePFX(pfxBytes, password); err != nil {
		if !strings.Contains(err.Error(), "indefinite length") {
			return fmt.Errorf("certstore: certificate does not parse, refusing to store: %w", err)
		}
		normalized, nerr := normalizePFX(pfxBytes, password)
		if nerr != nil {
			return fmt.Errorf("certstore: BER certificate — auto-conversion failed: %w", nerr)
		}
		if _, _, err2 := ParsePFX(normalized, password); err2 != nil {
			return fmt.Errorf("certstore: normalized certificate still invalid: %w", err2)
		}
		toStore = normalized
	}

	plaintext, err := json.Marshal(record{PfxBytes: toStore, Password: password})
	if err != nil {
		return fmt.Errorf("certstore: marshal: %w", err)
	}

	sealed, err := crypto.EncryptGCM(s.masterKey, plaintext)
	if err != nil {
		return fmt.Errorf("certstore: encrypt: %w", err)
	}

	return os.WriteFile(s.path(organizationID), sealed, 0o600)
}

func (s *Store) Load(organizationID string) (*tls.Certificate, error) {
	sealed, err := os.ReadFile(s.path(organizationID))
	if err != nil {
		return nil, fmt.Errorf("certstore: no certificate stored for this organization: %w", err)
	}

	plaintext, err := crypto.DecryptGCM(s.masterKey, sealed)
	if err != nil {
		return nil, fmt.Errorf("certstore: decrypt: %w", err)
	}

	var rec record
	if err := json.Unmarshal(plaintext, &rec); err != nil {
		return nil, fmt.Errorf("certstore: corrupted record: %w", err)
	}

	cert, key, err := ParsePFX(rec.PfxBytes, rec.Password)
	if err != nil {
		return nil, err
	}

	return &tls.Certificate{
		Certificate: [][]byte{cert.Raw},
		PrivateKey:  key,
		Leaf:        cert,
	}, nil
}

func (s *Store) Remove(organizationID string) error {
	err := os.Remove(s.path(organizationID))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("certstore: remove: %w", err)
	}
	return nil
}

func (s *Store) Exists(organizationID string) bool {
	_, err := os.Stat(s.path(organizationID))
	return err == nil
}

func (s *Store) pacPath(organizationID string) string {
	safe := filepath.Base(organizationID)
	return filepath.Join(s.dir, safe+".pac.enc")
}

func (s *Store) SavePAC(organizationID, pac string) error {
	sealed, err := crypto.EncryptGCM(s.masterKey, []byte(pac))
	if err != nil {
		return fmt.Errorf("certstore: encrypt PAC: %w", err)
	}
	return os.WriteFile(s.pacPath(organizationID), sealed, 0o600)
}

func (s *Store) LoadPAC(organizationID string) (string, error) {
	sealed, err := os.ReadFile(s.pacPath(organizationID))
	if err != nil {
		return "", fmt.Errorf("certstore: no PAC stored for this organization: %w", err)
	}
	plain, err := crypto.DecryptGCM(s.masterKey, sealed)
	if err != nil {
		return "", fmt.Errorf("certstore: decrypt PAC: %w", err)
	}
	return string(plain), nil
}

func ParsePFX(pfxBytes []byte, password string) (*x509.Certificate, interface{}, error) {
	privateKey, cert, err := pkcs12.Decode(pfxBytes, password)
	if err != nil {
		if strings.Contains(err.Error(), "indefinite length") {
			return nil, nil, fmt.Errorf(
				"certstore: PFX uses BER encoding (not supported) — "+
					"re-encode it with: .\\fix-pfx.ps1 -PfxPath \"cert.pfx\" -Password \"pass\": %w",
				err,
			)
		}
		return nil, nil, fmt.Errorf("certstore: failed to parse PFX (wrong password or corrupted file): %w", err)
	}
	return cert, privateKey, nil
}
