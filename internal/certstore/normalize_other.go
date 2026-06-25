//go:build !windows

package certstore

import "fmt"

func normalizePFX(_ []byte, _ string) ([]byte, error) {
	return nil, fmt.Errorf(
		"BER normalization requires Windows — on Linux/macOS re-encode with: " +
			"openssl pkcs12 -in cert.pfx -out cert.pem && " +
			"openssl pkcs12 -export -in cert.pem -out cert_fixed.pfx",
	)
}