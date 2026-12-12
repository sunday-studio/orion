package service

import (
	"errors"
	"fmt"
	"orion/core/internal/db"
	mailer "orion/core/internal/mail"
	"strings"
	"time"
)

// deliverEmailPayload mails every confirmed recipient once. Recipients already
// recorded for this delivery are skipped, so a retry after a partial SMTP
// failure only resends to the ones that missed it.
func (s *AlertService) deliverEmailPayload(channel db.AlertChannel, deliveryID string, payload AlertPayload, rec *SendRecord) error {
	if err := AlertEmailConfigured(s.cfg); err != nil {
		return newAlertDeliveryError("configure", err)
	}
	var recipients []db.AlertChannelRecipient
	if err := s.db.Where("channel_id = ? AND status = ?", channel.ID, "confirmed").Order("email ASC").Find(&recipients).Error; err != nil {
		return newAlertDeliveryError("channel_lookup", err)
	}
	if len(recipients) == 0 {
		return newAlertDeliveryError("configure", errors.New("no confirmed email recipients"))
	}
	if rec != nil {
		var notConfirmed int64
		s.db.Model(&db.AlertChannelRecipient{}).Where("channel_id = ? AND status <> ?", channel.ID, "confirmed").Count(&notConfirmed)
		rec.Skipped = int(notConfirmed)
	}
	var failures []string
	for _, recipient := range recipients {
		var already int64
		s.db.Model(&db.AlertDeliveryRecipient{}).Where("delivery_id = ? AND recipient_id = ?", deliveryID, recipient.ID).Count(&already)
		if already > 0 {
			continue
		}
		now := time.Now().UTC()
		unsubscribe := AlertEmailLink(s.cfg, "unsubscribe", SignAlertEmailToken(s.cfg, AlertEmailPurposeUnsubscribe, recipient.ID, 0, now))
		rendered := alertEmailRendered(payload, channel, unsubscribe)
		message := AlertEmailMessage{
			To:             recipient.Email,
			Subject:        rendered.Subject,
			Text:           rendered.Text,
			HTML:           rendered.HTML,
			IdempotencyKey: deliveryID + ":" + recipient.ID,
			Headers: map[string]string{
				"List-Unsubscribe":      "<" + unsubscribe + ">",
				"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
			},
		}
		if err := SendAlertEmail(s.cfg, message); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", recipient.Email, err))
			if emailSendShouldStop(err) {
				break // server unreachable, rate limited or key rejected: the remaining recipients are retried on the next attempt
			}
			continue
		}
		if rec != nil {
			rec.Delivered++
		}
		if err := s.db.Create(&db.AlertDeliveryRecipient{DeliveryID: deliveryID, RecipientID: recipient.ID, SentAt: now}).Error; err != nil {
			s.logger.Error("Failed to record email delivery; a retry may duplicate it", "delivery_id", deliveryID, "error", err)
		}
	}
	if len(failures) > 0 {
		return newAlertDeliveryError(s.cfg.Email().Provider, errors.New(strings.Join(failures, "; ")))
	}
	return nil
}

// alertEmailKind maps an alert event to the built-in template that renders it.
func alertEmailKind(eventType string) string {
	switch eventType {
	case "incident_opened":
		return "fired"
	case "incident_resolved":
		return "recovered"
	case "test":
		return "test"
	}
	return "update"
}

func alertEmailRendered(p AlertPayload, channel db.AlertChannel, unsubscribe string) mailer.Rendered {
	in := mailer.AlertInput{Kind: alertEmailKind(p.EventType), Title: p.Incident.Title, Heading: p.Summary.Title, Summary: p.Summary.Text,
		Status: p.Incident.Status, Severity: p.Incident.Severity, IncidentID: p.Incident.ID, LatestEvent: p.Incident.LatestEvent,
		OpenedAt: p.Incident.OpenedAt, SubjectPrefix: strings.TrimSpace(channel.EmailSubjectPrefix), UnsubscribeURL: unsubscribe}
	return mailer.Alert(in)
}

func emailSendShouldStop(err error) bool {
	var sendErr *mailer.SendError
	if errors.As(err, &sendErr) {
		return sendErr.Retryable || sendErr.Status == 401 || sendErr.Status == 403
	}
	return strings.HasPrefix(err.Error(), "smtp connect")
}
