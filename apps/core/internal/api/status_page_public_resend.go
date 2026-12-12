package api

import (
	"context"
	"net/mail"
	"orion/core/internal/config"
	mailer "orion/core/internal/mail"
	"strings"
)

func (s *Server) ensurePublicStatusResendConfigured() error {
	if strings.TrimSpace(s.cfg.PublicStatusURLOrigin) == "" || strings.TrimSpace(s.cfg.PublicStatusSubscriberSecret) == "" {
		return publicStatusMailNotConfiguredError()
	}
	email := s.cfg.Email()
	if strings.TrimSpace(email.From) == "" {
		return publicStatusMailNotConfiguredError()
	}
	if _, err := email.FromAddress(); err != nil {
		return publicStatusMailInvalidError()
	}
	if email.ReplyTo != "" {
		if _, err := mail.ParseAddress(email.ReplyTo); err != nil {
			return publicStatusMailInvalidError()
		}
	}
	if _, err := s.publicStatusPageOriginURL(); err != nil {
		return publicStatusMailInvalidError()
	}
	return nil
}

func (s *Server) deliverPublicStatusMailResend(message publicStatusMailMessage) error {
	email := s.cfg.Email()
	from, err := email.FromAddress()
	if err != nil {
		return publicStatusMailInvalidError()
	}
	// Without an explicit sender name, mail comes from the status page itself.
	if parsed, perr := mail.ParseAddress(email.From); perr == nil && parsed.Name == "" && email.FromNameSource == config.EmailSourceNone && message.FromName != "" {
		from.Name = sanitizePublicStatusMailHeader(message.FromName)
	}
	_, err = (&mailer.Resend{APIKey: email.APIKey}).Send(context.Background(), mailer.Message{
		From: from.String(), To: []string{message.To}, ReplyTo: email.ReplyTo, Subject: message.Subject, HTML: message.HTML, Text: message.Text, Headers: message.Headers,
	})
	if err != nil {
		s.logger.Warn("Status page email was not sent through Resend", "error", err)
	}
	return err
}

func publicStatusUnsubscribeHeaders(unsubscribeURL string) map[string]string {
	if unsubscribeURL == "" {
		return nil
	}
	return map[string]string{"List-Unsubscribe": "<" + unsubscribeURL + ">"}
}
