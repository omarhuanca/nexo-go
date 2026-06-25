package wsagent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nhooyr.io/websocket"
)

type Task struct {
	TaskID   string         `json:"task_id"`
	SaleID   int            `json:"sale_id"`
	Method   string         `json:"method"`
	Endpoint string         `json:"endpoint"`
	Payload  map[string]any `json:"payload"`
}

type Client struct {
	nexoURL       string // base URL for REST API calls (e.g. http://localhost:8000)
	reverbBaseURL string // base URL of the Reverb server (e.g. http://localhost:8080)
	reverbAppKey  string
	orgID         string
	agentToken    string
	taskCh        chan Task
}

func New(nexoURL, reverbBaseURL, reverbAppKey, orgID, agentToken string) *Client {
	return &Client{
		nexoURL:       strings.TrimRight(nexoURL, "/"),
		reverbBaseURL: strings.TrimRight(reverbBaseURL, "/"),
		reverbAppKey:  reverbAppKey,
		orgID:         orgID,
		agentToken:    agentToken,
		taskCh:        make(chan Task, 20),
	}
}

func (c *Client) Tasks() <-chan Task { return c.taskCh }
func (c *Client) RunWithReconnect(ctx context.Context) {
	backoff := time.Second
	for {
		if err := c.run(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
			wait := backoff - backoff/4 + jitter
			log.Printf("wsagent: disconnected (%v) — reconnecting in %v", err, wait.Round(time.Millisecond))
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if backoff < 64*time.Second {
				backoff *= 2
			}
		} else {
			backoff = time.Second
		}
	}
}

type pusherMsg struct {
	Event   string `json:"event"`
	Channel string `json:"channel,omitempty"`
	Data    string `json:"data"`
}

func (c *Client) wsURL() string {
	base := strings.Replace(c.reverbBaseURL, "https://", "wss://", 1)
	base = strings.Replace(base, "http://", "ws://", 1)
	return fmt.Sprintf("%s/app/%s?protocol=7&client=nexo-go&version=1.0.0", base, c.reverbAppKey)
}

func (c *Client) run(ctx context.Context) error {
	conn, _, err := websocket.Dial(ctx, c.wsURL(), nil)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	socketID, err := c.readConnectionEstablished(ctx, conn)
	if err != nil {
		return err
	}
	log.Printf("wsagent: connected, socket_id=%s", socketID)

	if err := c.subscribe(ctx, conn, socketID); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}

	go c.reconcile(ctx)

	return c.eventLoop(ctx, conn)
}

func (c *Client) readConnectionEstablished(ctx context.Context, conn *websocket.Conn) (string, error) {
	_, raw, err := conn.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read connection_established: %w", err)
	}
	var msg pusherMsg
	if err := json.Unmarshal(raw, &msg); err != nil {
		return "", fmt.Errorf("parse connection_established: %w", err)
	}
	if msg.Event != "pusher:connection_established" {
		return "", fmt.Errorf("unexpected first event: %q", msg.Event)
	}
	var data struct {
		SocketID string `json:"socket_id"`
	}
	if err := json.Unmarshal([]byte(msg.Data), &data); err != nil {
		return "", fmt.Errorf("parse socket_id: %w", err)
	}
	return data.SocketID, nil
}

func (c *Client) subscribe(ctx context.Context, conn *websocket.Conn, socketID string) error {
	channel := fmt.Sprintf("private-agent.%s", c.orgID)
	auth, err := c.fetchChannelAuth(ctx, socketID, channel)
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"event": "pusher:subscribe",
		"data": map[string]any{
			"channel": channel,
			"auth":    auth,
		},
	})
	return conn.Write(ctx, websocket.MessageText, payload)
}

func (c *Client) fetchChannelAuth(ctx context.Context, socketID, channel string) (string, error) {
	body := url.Values{}
	body.Set("socket_id", socketID)
	body.Set("channel_name", channel)

	req, err := http.NewRequestWithContext(ctx, "POST",
		c.nexoURL+"/api/agent/broadcasting-auth",
		strings.NewReader(body.Encode()),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.agentToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("channel auth: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("channel auth: HTTP %d", resp.StatusCode)
	}

	var envelope struct {
		Data struct {
			Auth string `json:"auth"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return "", fmt.Errorf("channel auth: parse response: %w", err)
	}
	return envelope.Data.Auth, nil
}

func (c *Client) eventLoop(ctx context.Context, conn *websocket.Conn) error {
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
		var msg pusherMsg
		if err := json.Unmarshal(raw, &msg); err != nil {
			log.Printf("wsagent: malformed message: %v", err)
			continue
		}
		c.handleMsg(ctx, conn, msg)
	}
}

func (c *Client) handleMsg(ctx context.Context, conn *websocket.Conn, msg pusherMsg) {
	switch msg.Event {
	case "pusher:ping":
		pong, _ := json.Marshal(map[string]string{"event": "pusher:pong", "data": "{}"})
		_ = conn.Write(ctx, websocket.MessageText, pong)

	case "pusher_internal:subscription_succeeded":
		log.Printf("wsagent: subscribed to %s", msg.Channel)

	case "fiscalization.requested":
		var task Task
		if err := json.Unmarshal([]byte(msg.Data), &task); err != nil {
			log.Printf("wsagent: bad task payload: %v", err)
			return
		}
		select {
		case c.taskCh <- task:
		default:
			log.Printf("wsagent: task buffer full, dropping task %s", task.TaskID)
		}
	}
}

func (c *Client) reconcile(ctx context.Context) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.nexoURL+"/api/agent/pending", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+c.agentToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("wsagent: reconciliation request failed: %v", err)
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var envelope struct {
		Data []Task `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		log.Printf("wsagent: parse pending tasks: %v", err)
		return
	}
	for _, task := range envelope.Data {
		c.taskCh <- task
	}
	if n := len(envelope.Data); n > 0 {
		log.Printf("wsagent: queued %d pending task(s) from reconciliation", n)
	}
}
