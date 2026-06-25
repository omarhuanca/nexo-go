//go:build windows

package certstore

import (
	"encoding/base64"
	"fmt"
	"os/exec"
	"strings"
)

func normalizePFX(pfxBytes []byte, password string) ([]byte, error) {
	pfxB64 := base64.StdEncoding.EncodeToString(pfxBytes)
	script := fmt.Sprintf(
		`$b=[Convert]::FromBase64String('%s');`+
			`$f=[System.Security.Cryptography.X509Certificates.X509KeyStorageFlags]::Exportable;`+
			`$c=New-Object System.Security.Cryptography.X509Certificates.X509Certificate2($b,'%s',$f);`+
			`[Convert]::ToBase64String($c.Export([System.Security.Cryptography.X509Certificates.X509ContentType]::Pkcs12,'%s'))`,
		pfxB64, escapePSStr(password), escapePSStr(password),
	)
	out, err := exec.Command("powershell.exe", "-NonInteractive", "-NoProfile", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("normalizePFX: powershell failed: %w", err)
	}
	result, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, fmt.Errorf("normalizePFX: invalid output: %w", err)
	}
	return result, nil
}

func escapePSStr(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
