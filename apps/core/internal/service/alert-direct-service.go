package service

import (
	"errors"
	"fmt"
	"net/url"
	"time"
)

// DirectNotification is an alert that is sent without any database write.
type DirectNotification struct {
	// Key identifies the condition (for example "core-storage"); it becomes the
	// synthetic incident id so receivers can group repeats.
	Key      string
	Title    string
	Text     string
	Severity string
}

// SendDirectNotification is the last-resort page for the case where Core cannot
// write to its own database (disk full, read-only filesystem, locked database).
// The normal pipeline (incident row, alert_deliveries row, lease UPDATE and
// attempt INSERT in ProcessDueDeliveries) needs several successful writes
// before anything leaves the process; when writes fail nothing is ever sent.
//
// This path only READS the alert channels (reads keep working on a full disk)
// and POSTs to every enabled webhook channel that subscribes to
// incident_opened. It records nothing, so there is no delivery history, no
// retry and no alert-route filtering or cooldown; callers must rate limit it.
// Email channels are not used: the email transport writes a per-recipient
// ledger and needs confirmed recipients. It returns how many channels accepted
// the notification.
func (s *AlertService) SendDirectNotification(n DirectNotification, now time.Time) (int, error) {
	channels, err := s.deliveryChannels()
	if err != nil {
		return 0, err
	}
	severity := n.Severity
	if severity == "" {
		severity = "critical"
	}
	payload := AlertPayload{
		Version:     AlertPayloadVersion,
		EventType:   "incident_opened",
		DeliveredAt: now.UTC(),
		Incident: AlertPayloadIncident{
			ID:          "direct-" + n.Key,
			Status:      "open",
			Severity:    severity,
			Title:       n.Title,
			OpenedAt:    now.UTC(),
			LastEventAt: now.UTC(),
			LatestEvent: n.Text,
		},
		Summary: AlertPayloadSummary{Title: n.Title, Text: n.Text},
	}

	sent := 0
	var firstErr error
	for _, channel := range channels {
		if !channel.Enabled || channel.Type != "webhook" || !subscribesToAlertEvent(channel, "incident_opened") {
			continue
		}
		if err := s.deliverWebhookPayload(channel, payload, &SendRecord{}); err != nil {
			s.logger.Error("Direct alert notification failed", "channel", channel.Name, "error", redactURLError(err))
			if firstErr == nil {
				firstErr = fmt.Errorf("channel %s: %w", channel.Name, err)
			}
			continue
		}
		sent++
	}
	return sent, firstErr
}

// redactURLError strips the path, query and credentials from the URL that Go embeds
// in request errors. Webhook URLs usually carry the secret (Slack and Discord tokens,
// ?key= parameters), and these errors end up in logs and delivery history.
func redactURLError(err error) error {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err
	}
	redacted := "(invalid url)"
	if u, perr := url.Parse(urlErr.URL); perr == nil && u.Host != "" {
		redacted = u.Scheme + "://" + u.Host
	}
	return &url.Error{Op: urlErr.Op, URL: redacted, Err: urlErr.Err}
}

// hasDirectChannel reports whether SendDirectNotification has an enabled webhook channel
// subscribed to incident_opened to send to.
func (s *AlertService) hasDirectChannel() bool {
	channels, err := s.deliveryChannels()
	if err != nil {
		return false
	}
	for _, channel := range channels {
		if channel.Enabled && channel.Type == "webhook" && subscribesToAlertEvent(channel, "incident_opened") {
			return true
		}
	}
	return false
}
