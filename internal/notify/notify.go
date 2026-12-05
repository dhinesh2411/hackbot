// Package notify sends one lightweight outbound webhook per event. It is
// deliberately not a notification preference system.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Notifier posts Slack-compatible JSON to one webhook URL.
type Notifier struct {
	URL    string
	Client *http.Client
	Log    *slog.Logger
}

func New(url string, log *slog.Logger) *Notifier {
	return &Notifier{URL: strings.TrimSpace(url), Client: &http.Client{Timeout: 10 * time.Second}, Log: log}
}

// Enabled reports whether a webhook is configured.
func (n *Notifier) Enabled() bool { return n != nil && n.URL != "" }

// Send posts one event. No retries: one outbound call per event.
func (n *Notifier) Send(ctx context.Context, event string, fields map[string]any) {
	if !n.Enabled() {
		return
	}
	text := "Hackbot: " + event
	if v, ok := fields["text"].(string); ok && v != "" {
		text = v
	}
	payload := map[string]any{"text": text, "event": event}
	for k, v := range fields {
		if k != "text" {
			payload[k] = v
		}
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.URL, bytes.NewReader(body))
	if err != nil {
		if n.Log != nil {
			n.Log.Warn("notify build", "err", err, "event", event)
		}
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.Client.Do(req)
	if err != nil {
		if n.Log != nil {
			n.Log.Warn("notify send", "err", err, "event", event)
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && n.Log != nil {
		n.Log.Warn("notify webhook", "status", resp.StatusCode, "event", event)
	}
}
