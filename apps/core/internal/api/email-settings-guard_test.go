package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSendTestEmailIsRateLimited(t *testing.T) {
	server, jwt := authedServer(t)
	var last int
	for i := 0; i < 25; i++ {
		last = bearer(t, server, http.MethodPost, "/v1/settings/email/test", jwt, gin.H{"to": "not-an-address"}).Code
		if last == http.StatusTooManyRequests {
			if i < 20 {
				t.Fatalf("limited after only %d requests", i)
			}
			return
		}
	}
	t.Fatalf("never rate limited, last status %d", last)
}

func TestEmailSettingsKeyMaskIsHiddenFromAPITokens(t *testing.T) {
	server, jwt := authedServer(t)
	server.cfg.ResendAPIKey = testResendKey
	r := bearer(t, server, http.MethodPost, "/v1/settings/api-tokens", jwt, gin.H{"name": "reader", "scope": "read"})
	var created struct {
		Data struct {
			Token APITokenCreated `json:"token"`
		} `json:"data"`
	}
	json.Unmarshal(r.Body.Bytes(), &created)
	session := bearer(t, server, http.MethodGet, "/v1/settings/email", jwt, nil)
	if !strings.Contains(session.Body.String(), "key_mask") {
		t.Fatalf("session should see the mask: %s", session.Body.String())
	}
	token := bearer(t, server, http.MethodGet, "/v1/settings/email", created.Data.Token.Token, nil)
	if token.Code != http.StatusOK || !strings.Contains(token.Body.String(), `"key_configured":true`) || strings.Contains(token.Body.String(), "key_mask") || strings.Contains(token.Body.String(), testResendKey[len(testResendKey)-4:]) {
		t.Fatalf("token view = %d %s", token.Code, token.Body.String())
	}
}
