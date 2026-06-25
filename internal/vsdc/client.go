package vsdc

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

//go:embed certs/taxcore-root-ca.cer
var taxcoreRootCA []byte

//go:embed certs/taxcore-sandbox-issuing-ca.cer
var taxcoreSandboxIssuingCA []byte

var vsdcURLOID = regexp.MustCompile(`^1\.3\.6\.1\.4\.1\.49952\.\d+\.\d+\.7$`)

func ExtractVsdcURL(cert *x509.Certificate) (string, error) {
	for _, ext := range cert.Extensions {
		if vsdcURLOID.MatchString(ext.Id.String()) {
			url := strings.TrimSpace(string(ext.Value))
			if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				return "", fmt.Errorf("vsdc: certificate OID contains an invalid URL: %q", url)
			}
			return url, nil
		}
	}
	return "", fmt.Errorf("vsdc: V-SDC URL OID (1.3.6.1.4.1.49952.X.Y.7) not found in certificate")
}

// buildCAPool builds a certificate pool with TaxCore's CA chain.
// Falls back to the system pool if the embedded certs cannot be parsed.
func buildCAPool() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	for _, data := range [][]byte{taxcoreRootCA, taxcoreSandboxIssuingCA} {
		if cert, err := parseCert(data); err == nil {
			pool.AddCert(cert)
		}
	}
	return pool
}

func parseCert(data []byte) (*x509.Certificate, error) {
	if block, _ := pem.Decode(data); block != nil {
		return x509.ParseCertificate(block.Bytes)
	}
	return x509.ParseCertificate(data)
}

type Client struct {
	httpClient *http.Client
	baseURL    string
	pac        string
}

func New(cert tls.Certificate, baseURL, pac string) *Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			Certificates:  []tls.Certificate{cert},
			RootCAs:       buildCAPool(),
			MinVersion:    tls.VersionTLS12,
			Renegotiation: tls.RenegotiateOnceAsClient,
		},
	}
	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
		},
		baseURL: strings.TrimRight(baseURL, "/"),
		pac:     pac,
	}
}

func (c *Client) Call(method, endpoint string, payload map[string]any) (int, map[string]any, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, fmt.Errorf("vsdc: marshal payload: %w", err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, c.baseURL+endpoint, body)
	if err != nil {
		return 0, nil, fmt.Errorf("vsdc: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("PAC", c.pac)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("vsdc: request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("vsdc: read response: %w", err)
	}

	var decoded map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return resp.StatusCode, nil, fmt.Errorf("vsdc: response is not valid JSON: %w", err)
		}
	}

	if resp.StatusCode >= 400 {
		return resp.StatusCode, decoded, fmt.Errorf("vsdc: V-SDC returned HTTP %d", resp.StatusCode)
	}

	return resp.StatusCode, decoded, nil
}