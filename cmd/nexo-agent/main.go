package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/auspac/nexo-agent/internal/certstore"
	"github.com/auspac/nexo-agent/internal/config"
	"github.com/auspac/nexo-agent/internal/crypto"
	"github.com/auspac/nexo-agent/internal/vsdc"
	"github.com/auspac/nexo-agent/internal/wsagent"
)

const agentVersion = "0.2.0"

func main() {
	setupLogging()

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "setup":
			runSetup(os.Args[2:])
			return
		case "cert":
			runCert(os.Args[2:])
			return
		case "version":
			fmt.Println("nexo-agent", agentVersion)
			return
		}
	}

	runDaemon()
}

func runDaemon() {
	masterKey, err := crypto.LoadOrCreateMasterKey()
	if err != nil {
		log.Fatalf("nexo-agent: master key: %v", err)
	}

	cfg, err := config.Load(masterKey)
	if err != nil {
		log.Fatalf("nexo-agent: %v", err)
	}

	store, err := certstore.Open()
	if err != nil {
		log.Fatalf("nexo-agent: certificate store: %v", err)
	}

	remote, err := fetchRemoteConfig(cfg.NexoURL, cfg.AgentToken)
	if err != nil {
		log.Fatalf("nexo-agent: fetch remote config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reverbBaseURL := fmt.Sprintf("%s://%s:%d", remote.ReverbScheme, remote.ReverbHost, remote.ReverbPort)
	log.Printf("nexo-agent %s starting (org=%s, api=%s, reverb=%s)", agentVersion, cfg.OrganizationID, cfg.NexoURL, reverbBaseURL)

	client := wsagent.New(cfg.NexoURL, reverbBaseURL, remote.ReverbAppKey, cfg.OrganizationID, cfg.AgentToken)
	go client.RunWithReconnect(ctx)

	for {
		select {
		case <-ctx.Done():
			log.Println("nexo-agent: shutting down")
			return
		case task := <-client.Tasks():
			go processTask(store, cfg, task)
		}
	}
}

func fetchRemoteConfig(nexoURL, agentToken string) (*config.RemoteConfig, error) {
	req, err := http.NewRequest("GET", nexoURL+"/api/agent/config", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+agentToken)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("server returned HTTP %d: %s", resp.StatusCode, string(body))
	}

	var envelope struct {
		Data config.RemoteConfig `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if envelope.Data.ReverbAppKey == "" {
		return nil, fmt.Errorf("server returned empty reverb_app_key")
	}
	return &envelope.Data, nil
}

func processTask(store *certstore.Store, cfg *config.Config, task wsagent.Task) {
	log.Printf("nexo-agent: task %s — sale %d", task.TaskID, task.SaleID)

	cert, err := store.Load(cfg.OrganizationID)
	if err != nil {
		reportResult(cfg, task, false, nil, "certificate not found — run 'nexo-agent cert' to store it")
		return
	}

	pac, err := store.LoadPAC(cfg.OrganizationID)
	if err != nil {
		reportResult(cfg, task, false, nil, "PAC not stored — run 'nexo-agent cert' to store it")
		return
	}

	baseURL, err := vsdc.ExtractVsdcURL(cert.Leaf)
	if err != nil {
		reportResult(cfg, task, false, nil, err.Error())
		return
	}

	method := task.Method
	if method == "" {
		method = "POST"
	}

	status, data, err := vsdc.New(*cert, baseURL, pac).Call(method, task.Endpoint, task.Payload)
	if err != nil {
		reportResult(cfg, task, false, map[string]any{"http_status": status, "body": data}, err.Error())
		return
	}

	log.Printf("nexo-agent: task %s completed (HTTP %d)", task.TaskID, status)
	reportResult(cfg, task, true, data, "")
}

func reportResult(cfg *config.Config, task wsagent.Task, ok bool, fiscalResult map[string]any, errMsg string) {
	fiscalNumber := ""
	if ok && fiscalResult != nil {
		if n, cast := fiscalResult["invoiceNumber"].(string); cast {
			fiscalNumber = n
		}
	}

	body, _ := json.Marshal(map[string]any{
		"sale_id":       task.SaleID,
		"task_id":       task.TaskID,
		"ok":            ok,
		"fiscal_number": fiscalNumber,
		"fiscal_result": fiscalResult,
		"error":         errMsg,
	})

	req, err := http.NewRequest("POST", cfg.NexoURL+"/api/agent/result", bytes.NewReader(body))
	if err != nil {
		log.Printf("nexo-agent: build result request: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.AgentToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("nexo-agent: post result: %v", err)
		return
	}
	resp.Body.Close()
	log.Printf("nexo-agent: result reported for task %s (HTTP %d)", task.TaskID, resp.StatusCode)
}

func runSetup(args []string) {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	orgID := fs.String("org-id", "", "Organization ID (required)")
	nexoURL := fs.String("nexo-url", "", "Nexo server base URL, e.g. https://backendnexo.shop (required)")
	token := fs.String("token", "", "Agent token from POST /api/agent/token (required)")
	_ = fs.Parse(args)

	if *orgID == "" || *nexoURL == "" || *token == "" {
		fs.Usage()
		os.Exit(1)
	}

	masterKey, err := crypto.LoadOrCreateMasterKey()
	if err != nil {
		log.Fatalf("setup: master key: %v", err)
	}

	cfg := &config.Config{
		OrganizationID: *orgID,
		NexoURL:        strings.TrimRight(*nexoURL, "/"),
		AgentToken:     *token,
	}
	if err := config.Save(masterKey, cfg); err != nil {
		log.Fatalf("setup: save config: %v", err)
	}

	if _, err := fetchRemoteConfig(cfg.NexoURL, cfg.AgentToken); err != nil {
		log.Fatalf("setup: could not connect to server — check nexo-url and token: %v", err)
	}

	fmt.Println("Setup complete. Run 'nexo-agent cert' to store the TaxCore certificate.")
}

func runCert(args []string) {
	fs := flag.NewFlagSet("cert", flag.ExitOnError)
	pfxPath := fs.String("pfx", "", "Path to .pfx / .p12 certificate file (required)")
	password := fs.String("password", "", "PFX password (required)")
	pac := fs.String("pac", "", "PAC (POS Authentication Code) (required)")
	_ = fs.Parse(args)

	if *pfxPath == "" || *password == "" || *pac == "" {
		fs.Usage()
		os.Exit(1)
	}

	masterKey, err := crypto.LoadOrCreateMasterKey()
	if err != nil {
		log.Fatalf("cert: master key: %v", err)
	}

	cfg, err := config.Load(masterKey)
	if err != nil {
		log.Fatalf("cert: %v", err)
	}

	pfxBytes, err := os.ReadFile(*pfxPath)
	if err != nil {
		log.Fatalf("cert: read pfx: %v", err)
	}

	store, err := certstore.Open()
	if err != nil {
		log.Fatalf("cert: open store: %v", err)
	}

	if err := store.Save(cfg.OrganizationID, pfxBytes, *password); err != nil {
		log.Fatalf("cert: store certificate: %v", err)
	}
	if err := store.SavePAC(cfg.OrganizationID, *pac); err != nil {
		log.Fatalf("cert: store PAC: %v", err)
	}

	cert, err := store.Load(cfg.OrganizationID)
	if err != nil {
		log.Fatalf("cert: verify stored certificate: %v", err)
	}
	vsdcURL, err := vsdc.ExtractVsdcURL(cert.Leaf)
	if err != nil {
		log.Fatalf("cert: extract V-SDC URL: %v", err)
	}

	fmt.Printf("Certificate stored. V-SDC URL: %s\n", vsdcURL)
	fmt.Printf("Expires: %s\n", cert.Leaf.NotAfter.Format("2006-01-02"))
}

func setupLogging() {
	base, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dir := filepath.Join(base, "NexoAgent")
	_ = os.MkdirAll(dir, 0o700)
	f, err := os.OpenFile(filepath.Join(dir, "agent.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lshortfile)
}
