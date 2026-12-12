package mail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const fakeKey = "re_test_not_a_real_key"

func resendServer(t *testing.T, status int, body string, capture func(*http.Request, map[string]any)) *Resend {
	t.Helper()
	resendMinInterval = 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if capture != nil {
			capture(r, payload)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Resend{APIKey: fakeKey, Endpoint: srv.URL}
}

func TestResendSendSuccessSendsKeyHeadersAndBody(t *testing.T) {
	var gotAuth, gotIdem string
	var gotBody map[string]any
	r := resendServer(t, 200, `{"id":"msg_1"}`, func(req *http.Request, body map[string]any) {
		gotAuth, gotIdem, gotBody = req.Header.Get("Authorization"), req.Header.Get("Idempotency-Key"), body
	})
	id, err := r.Send(context.Background(), Message{From: "Orion <a@example.com>", To: []string{"b@example.com"}, Subject: "s", HTML: "<p>h</p>", Text: "t",
		ReplyTo: "r@example.com", Headers: map[string]string{"List-Unsubscribe": "<https://x>"}, IdempotencyKey: "d1:r1"})
	if err != nil || id != "msg_1" {
		t.Fatalf("Send = %q, %v", id, err)
	}
	if gotAuth != "Bearer "+fakeKey || gotIdem != "d1:r1" {
		t.Fatalf("auth %q idem %q", gotAuth, gotIdem)
	}
	if gotBody["from"] != "Orion <a@example.com>" || gotBody["reply_to"] != "r@example.com" || gotBody["html"] != "<p>h</p>" || gotBody["text"] != "t" {
		t.Fatalf("body = %v", gotBody)
	}
	if to, _ := gotBody["to"].([]any); len(to) != 1 {
		t.Fatalf("to = %v", gotBody["to"])
	}
}

func TestResendErrorsAreClassifiedAndNeverLeakTheKey(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		retryable bool
		contains  string
	}{
		{401, `{"message":"API key is invalid"}`, false, "invalid"},
		{422, `{"message":"The example.com domain is not verified. key ` + fakeKey + `"}`, false, "not verified"},
		{429, `{"message":"Too many requests"}`, true, "Too many"},
		{500, `oops`, true, "Internal Server Error"},
	}
	for _, tc := range cases {
		r := resendServer(t, tc.status, tc.body, nil)
		_, err := r.Send(context.Background(), Message{From: "a@example.com", To: []string{"b@example.com"}, Subject: "s"})
		se, ok := err.(*SendError)
		if !ok || se.Status != tc.status || se.Retryable != tc.retryable || !strings.Contains(se.Message, tc.contains) {
			t.Fatalf("status %d: %#v", tc.status, err)
		}
		if strings.Contains(err.Error(), fakeKey) {
			t.Fatalf("error leaks the key: %v", err)
		}
	}
}

func TestResendTimeoutIsRetryableAndMissingKeyIsNot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer srv.Close()
	resendMinInterval = 0
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := (&Resend{APIKey: fakeKey, Endpoint: srv.URL}).Send(ctx, Message{To: []string{"b@example.com"}})
	if se, ok := err.(*SendError); !ok || !se.Retryable {
		t.Fatalf("timeout err = %#v", err)
	}
	if _, err := (&Resend{}).Send(context.Background(), Message{}); err == nil || err.(*SendError).Retryable {
		t.Fatalf("missing key err = %v", err)
	}
}

func TestAlertTemplateEscapesHostileTitlesAndHasTextTwin(t *testing.T) {
	r := Alert(AlertInput{Kind: "fired", Title: `<script>alert(1)</script> & "db"`, Status: "open", Severity: "critical", IncidentID: "inc-1",
		OpenedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), UnsubscribeURL: "https://orion.test/alerts/email/unsubscribe/tok", SubjectPrefix: "[prod]"})
	if strings.Contains(r.HTML, "<script>") || !strings.Contains(r.HTML, "&lt;script&gt;") {
		t.Fatalf("HTML not escaped:\n%s", r.HTML)
	}
	if !strings.HasPrefix(r.Subject, "[prod] [Orion] ALERT: ") {
		t.Fatalf("subject = %q", r.Subject)
	}
	for _, want := range []string{"Status: open", "Severity: critical", "Incident: inc-1", "Unsubscribe: https://orion.test/alerts/email/unsubscribe/tok"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, r.Text)
		}
	}
	if !strings.Contains(r.HTML, `href="https://orion.test/alerts/email/unsubscribe/tok"`) || len(r.HTML) > 100<<10 {
		t.Fatalf("unsubscribe link missing or HTML too large")
	}
}

func TestEveryTemplateRendersSubjectHTMLAndText(t *testing.T) {
	now := time.Now()
	all := map[string]Rendered{
		"alert-recovered": Alert(AlertInput{Kind: "recovered", Title: "t", OpenedAt: now}),
		"alert-test":      Alert(AlertInput{Kind: "test", Title: "t", OpenedAt: now}),
		"recipient":       RecipientConfirm("oncall", "https://orion.test/c"),
		"subscribe":       StatusSubscribeConfirm("Acme Status", "https://s.test/c"),
		"incident":        IncidentUpdate("Acme", "DB down", "investigating", "We are looking", "https://s.test/i", "https://s.test/u"),
		"maintenance":     Maintenance("Acme", "Upgrade", "Jan 2 to Jan 3", "API", "desc", "https://s.test/u"),
		"email-test":      EmailTest(now),
	}
	for name, r := range all {
		if r.Subject == "" || !strings.Contains(r.HTML, "</html>") || strings.TrimSpace(r.Text) == "" {
			t.Errorf("%s incomplete: %+v", name, r)
		}
	}
	if !strings.Contains(all["subscribe"].Text, "https://s.test/c") || !strings.Contains(all["alert-recovered"].Subject, "Resolved") {
		t.Fatal("template content wrong")
	}
	if strings.ContainsAny(Alert(AlertInput{Title: "a\r\nBcc: x@y.z", OpenedAt: now}).Subject, "\r\n") {
		t.Fatal("subject allows header injection")
	}
}

func TestResendQueueFailsFastWhenBackedUp(t *testing.T) {
	prevMin, prevMax := resendMinInterval, resendMaxWait
	resendMinInterval, resendMaxWait = time.Hour, time.Second
	resendGate.mu.Lock()
	resendGate.next = time.Time{}
	resendGate.mu.Unlock()
	t.Cleanup(func() {
		resendMinInterval, resendMaxWait = prevMin, prevMax
		resendGate.mu.Lock()
		resendGate.next = time.Time{}
		resendGate.mu.Unlock()
	})
	if err := waitForResendSlot(context.Background()); err != nil {
		t.Fatalf("first slot: %v", err)
	}
	start := time.Now()
	if err := waitForResendSlot(context.Background()); !errors.Is(err, errResendQueueFull) {
		t.Fatalf("second slot err = %v, want queue full", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("a backed-up queue must not block")
	}
}
