package service

import (
	"context"
	"errors"
	"net/mail"
	"orion/core/internal/config"
	mailer "orion/core/internal/mail"
	"strings"
	"time"
)

func resendMessage(email config.EmailSettings, message AlertEmailMessage) (mailer.Message, error) {
	from, err := email.FromAddress()
	if err != nil {
		return mailer.Message{}, errors.New("the sender address is not a valid email address")
	}
	to, err := mail.ParseAddress(message.To)
	if err != nil {
		return mailer.Message{}, errors.New("invalid recipient address")
	}
	return mailer.Message{From: from.String(), To: []string{to.Address}, ReplyTo: email.ReplyTo, Subject: message.Subject, HTML: message.HTML, Text: message.Text,
		Headers: message.Headers, IdempotencyKey: message.IdempotencyKey}, nil
}

// sendAlertEmailResend sends through Resend and returns the provider message id.
func sendAlertEmailResend(cfg *config.Config, message AlertEmailMessage) (string, error) {
	email := cfg.Email()
	msg, err := resendMessage(email, message)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return (&mailer.Resend{APIKey: email.APIKey}).Send(ctx, msg)
}

// SendEmailTest sends the email-test template to one address, for Settings, Email. It returns the
// provider message id, or Resend's own error text (for example an unverified domain).
func SendEmailTest(cfg *config.Config, to string) (string, error) {
	rendered := mailer.EmailTest(timeNow())
	msg := AlertEmailMessage{To: to, Subject: rendered.Subject, Text: rendered.Text, HTML: rendered.HTML}
	email := cfg.Email()
	if email.Provider != config.EmailProviderResend {
		return "", errAlertEmailOff
	}
	if _, err := email.FromAddress(); err != nil {
		return "", errors.New("set the sender address first; it must be on a domain verified in Resend")
	}
	id, err := sendAlertEmailResend(cfg, msg)
	if err != nil {
		return "", errors.New(strings.TrimPrefix(err.Error(), "resend: "))
	}
	return id, nil
}

var timeNow = func() time.Time { return time.Now().UTC() }
