package protocol

type Request struct {
	ID   string `json:"id"`
	Type string `json:"type"`

	OrganizationID string `json:"organizationId,omitempty"`

	PfxBase64 string `json:"pfxBase64,omitempty"`
	Password  string `json:"password,omitempty"`

	VsdcURL  string         `json:"vsdcUrl,omitempty"`
	Pac      string         `json:"pac,omitempty"`
	Endpoint string         `json:"endpoint,omitempty"`
	Method   string         `json:"method,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
}

const (
	RequestPing              = "ping"
	RequestStoreCertificate  = "store_certificate"
	RequestRemoveCertificate = "remove_certificate"
	RequestCertificateStatus = "certificate_status"
	RequestCallVsdc          = "call_vsdc"
)

type Response struct {
	ID      string         `json:"id"`
	OK      bool           `json:"ok"`
	Error   string         `json:"error,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	Version string         `json:"version,omitempty"`
}
