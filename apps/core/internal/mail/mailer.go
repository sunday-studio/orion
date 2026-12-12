// Package mail sends Orion's email through Resend and renders the built-in templates.
package mail

import (
	"context"
	"fmt"
)

// Message is one outbound email with an HTML body and its plain-text twin.
type Message struct {
	// From is the full sender, for example "Orion <alerts@example.com>".
	From    string
	To      []string
	ReplyTo string
	Subject string
	HTML    string
	Text    string
	Headers map[string]string
	// IdempotencyKey makes a retried send safe: the provider drops a repeat of the same key (24 h).
	IdempotencyKey string
}

// Mailer delivers a message and returns the provider's message id.
type Mailer interface {
	Send(ctx context.Context, m Message) (string, error)
}

// SendError is a failed send. Retryable errors (rate limit, provider outage, network) are worth
// another attempt; the others (bad key, unverified domain, invalid address) need an operator.
type SendError struct {
	Status    int
	Retryable bool
	// Message is safe to show to an operator; it never contains the API key.
	Message string
}

func (e *SendError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("resend: %s (HTTP %d)", e.Message, e.Status)
	}
	return "resend: " + e.Message
}
