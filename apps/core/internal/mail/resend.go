package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ResendEndpoint is the Resend send-email API. Tests point it at a local server.
var ResendEndpoint = "https://api.resend.com/emails"

// resendMinInterval spaces sends from this process. Resend allows 10 requests a second per team by default.
var resendMinInterval = 120 * time.Millisecond

// resendMaxWait bounds how long a send queues behind earlier sends; a flood fails fast instead of stalling alert mail.
var resendMaxWait = 20 * time.Second

var resendGate struct {
	mu   sync.Mutex
	next time.Time
}

// Resend is a Mailer over the Resend HTTP API (no SDK).
type Resend struct {
	APIKey string
	// Endpoint overrides ResendEndpoint (tests).
	Endpoint string
	Client   *http.Client
}

type resendRequest struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	Subject string            `json:"subject"`
	HTML    string            `json:"html,omitempty"`
	Text    string            `json:"text,omitempty"`
	ReplyTo string            `json:"reply_to,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

var errResendQueueFull = errors.New("resend send queue is full")

func waitForResendSlot(ctx context.Context) error {
	resendGate.mu.Lock()
	now := time.Now()
	slot := resendGate.next
	if slot.Before(now) {
		slot = now
	}
	if slot.Sub(now) > resendMaxWait {
		resendGate.mu.Unlock()
		return errResendQueueFull
	}
	resendGate.next = slot.Add(resendMinInterval)
	resendGate.mu.Unlock()
	if d := slot.Sub(now); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Send posts the message. Errors are *SendError and never contain the API key.
func (r *Resend) Send(ctx context.Context, m Message) (string, error) {
	if strings.TrimSpace(r.APIKey) == "" {
		return "", &SendError{Message: "no Resend API key is configured"}
	}
	body, err := json.Marshal(resendRequest{From: m.From, To: m.To, Subject: m.Subject, HTML: m.HTML, Text: m.Text, ReplyTo: m.ReplyTo, Headers: m.Headers})
	if err != nil {
		return "", &SendError{Message: "could not encode the message"}
	}
	if err := waitForResendSlot(ctx); err != nil {
		if errors.Is(err, errResendQueueFull) {
			return "", &SendError{Retryable: true, Message: "too many emails are queued to send; try again shortly"}
		}
		return "", &SendError{Retryable: true, Message: "cancelled while waiting to send"}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	endpoint := r.Endpoint
	if endpoint == "" {
		endpoint = ResendEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", &SendError{Message: "could not build the request"}
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "orion-core")
	if key := m.IdempotencyKey; key != "" {
		if len(key) > 256 {
			key = key[:256]
		}
		req.Header.Set("Idempotency-Key", key)
	}
	client := r.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// The transport error can echo the URL but never the Authorization header; scrub anyway.
		msg := "could not reach Resend"
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "Resend did not answer in time"
		}
		return "", &SendError{Retryable: true, Message: msg}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var ok struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &ok)
		return ok.ID, nil
	}
	var failure struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &failure)
	msg := strings.TrimSpace(strings.ReplaceAll(failure.Message, r.APIKey, "[redacted]"))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	return "", &SendError{Status: resp.StatusCode, Retryable: retryable, Message: msg}
}
