package mail

import (
	"bytes"
	"embed"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
	"time"
)

//go:embed templates/layout.html templates/layout.txt
var templateFS embed.FS

var (
	htmlLayout = htmltemplate.Must(htmltemplate.ParseFS(templateFS, "templates/layout.html"))
	textLayout = texttemplate.Must(texttemplate.ParseFS(templateFS, "templates/layout.txt"))
)

// Rendered is one built-in template filled in: subject, HTML and its plain-text twin.
type Rendered struct {
	Subject string
	HTML    string
	Text    string
}

type row struct{ Label, Value string }

type button struct{ Label, URL string }

// view is what the shared layout draws. Every field is escaped by html/template.
type view struct {
	Brand          string
	Title          string
	Preheader      string
	Accent         string
	Paragraphs     []string
	Rows           []row
	Button         *button
	Footer         []string
	UnsubscribeURL string
}

const (
	accentAlert = "#dc2626"
	accentOK    = "#16a34a"
	accentInfo  = "#2563eb"
)

func render(subject string, v view) Rendered {
	var html, text bytes.Buffer
	if err := htmlLayout.Execute(&html, v); err != nil {
		html.Reset()
	}
	if err := textLayout.Execute(&text, v); err != nil {
		text.Reset()
	}
	return Rendered{Subject: cleanHeader(subject), HTML: html.String(), Text: text.String()}
}

func cleanHeader(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
}

// AlertInput is what the alert templates show.
type AlertInput struct {
	// Kind is fired, recovered or test.
	Kind  string
	Title string
	// Heading is the headline in the body; it defaults to Title (the subject always uses Title).
	Heading     string
	Summary     string
	Status      string
	Severity    string
	IncidentID  string
	LatestEvent string
	OpenedAt    time.Time
	// IncidentURL is optional; the button is left out when empty.
	IncidentURL    string
	SubjectPrefix  string
	UnsubscribeURL string
}

// Alert renders alert-fired, alert-recovered or alert-test (any other kind renders as a generic update).
func Alert(in AlertInput) Rendered {
	label, accent := "ALERT", accentAlert
	switch in.Kind {
	case "fired":
	case "recovered":
		label, accent = "Resolved", accentOK
	case "test":
		label, accent = "Test", accentInfo
	default:
		label, accent = "Update", accentInfo
	}
	heading := in.Heading
	if heading == "" {
		heading = in.Title
	}
	v := view{Brand: "Orion alert", Title: heading, Preheader: label + ": " + in.Title, Accent: accent, UnsubscribeURL: in.UnsubscribeURL,
		Footer: []string{"You receive this because you confirmed alert emails from Orion."}}
	if in.Summary != "" {
		v.Paragraphs = append(v.Paragraphs, in.Summary)
	}
	v.Rows = []row{{"Status", in.Status}, {"Severity", in.Severity}, {"Incident", in.IncidentID}}
	if in.LatestEvent != "" {
		v.Rows = append(v.Rows, row{"Latest event", in.LatestEvent})
	}
	v.Rows = append(v.Rows, row{"Opened", in.OpenedAt.UTC().Format(time.RFC1123)})
	if in.IncidentURL != "" {
		v.Button = &button{"Open in Orion", in.IncidentURL}
	}
	subject := "[Orion] " + label + ": " + in.Title
	if prefix := strings.TrimSpace(in.SubjectPrefix); prefix != "" {
		subject = prefix + " " + subject
	}
	return render(subject, v)
}

// RecipientConfirm renders alert-recipient-confirm.
func RecipientConfirm(channelName, confirmURL string) Rendered {
	return render("Confirm Orion alert emails", view{
		Brand: "Orion alerts", Title: "Confirm alert emails", Accent: accentInfo, Preheader: "Confirm to start receiving alerts",
		Paragraphs: []string{"Someone added this address to the Orion alert channel \"" + channelName + "\".", "To start receiving alerts, confirm below. The link is valid for 72 hours."},
		Button:     &button{"Confirm alert emails", confirmURL},
		Footer:     []string{"If you did not expect this, ignore this email; no alerts will be sent."},
	})
}

// StatusSubscribeConfirm renders status-subscribe-confirm.
func StatusSubscribeConfirm(pageTitle, confirmURL string) Rendered {
	return render("Confirm your "+pageTitle+" subscription", view{
		Brand: pageTitle, Title: "Confirm your subscription", Accent: accentInfo, Preheader: "Confirm to get status updates",
		Paragraphs: []string{"Confirm your subscription to " + pageTitle + " to get incident and maintenance updates by email."},
		Button:     &button{"Confirm subscription", confirmURL},
		Footer:     []string{"If you did not request this subscription, you can ignore this email."},
	})
}

// IncidentUpdate renders incident-update.
func IncidentUpdate(pageTitle, incidentTitle, status, message, incidentURL, unsubscribeURL string) Rendered {
	v := view{Brand: pageTitle + " status update", Title: incidentTitle, Accent: accentAlert, Preheader: status + ": " + incidentTitle,
		Rows: []row{{"Status", status}}, UnsubscribeURL: unsubscribeURL, Footer: []string{"You receive this because you subscribed to " + pageTitle + "."}}
	if message != "" {
		v.Paragraphs = []string{message}
	}
	if incidentURL != "" {
		v.Button = &button{"View incident", incidentURL}
	}
	return render(pageTitle+": "+incidentTitle, v)
}

// Maintenance renders the scheduled maintenance notice sent to status page subscribers.
func Maintenance(pageTitle, windowTitle, window, affected, description, unsubscribeURL string) Rendered {
	v := view{Brand: pageTitle, Title: "Scheduled maintenance: " + windowTitle, Accent: accentInfo, Preheader: window,
		Rows: []row{{"When", window}, {"Affected", affected}}, UnsubscribeURL: unsubscribeURL,
		Footer: []string{"You receive this because you subscribed to " + pageTitle + "."}}
	if description != "" {
		v.Paragraphs = []string{description}
	}
	return render(pageTitle+": scheduled maintenance, "+windowTitle, v)
}

// EmailTest renders email-test, sent from Settings, Email.
func EmailTest(sentAt time.Time) Rendered {
	return render("[Orion] Test email", view{
		Brand: "Orion", Title: "Email is working", Accent: accentOK, Preheader: "Your Resend setup can send mail",
		Paragraphs: []string{"This test email was sent by your Orion instance. Alerts and status page mail will arrive the same way."},
		Rows:       []row{{"Sent", sentAt.UTC().Format(time.RFC1123)}},
	})
}
