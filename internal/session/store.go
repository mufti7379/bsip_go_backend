package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/domain"

	"github.com/gin-gonic/gin"
)

const (
	CookieName = "ci_session"
	keyPrefix  = "web_sess:"
)

// Manager manages cookie-backed server-side sessions in Redis/memory cache.
type Manager struct {
	store        cache.Store
	cookieSecure bool
}

func NewManager(store cache.Store, cookieSecure bool) *Manager {
	return &Manager{store: store, cookieSecure: cookieSecure}
}

func (m *Manager) Load(c *gin.Context) (string, *domain.WebSessionData) {
	sid, err := c.Cookie(CookieName)
	if err != nil || sid == "" {
		return "", &domain.WebSessionData{}
	}
	raw, ok, err := m.store.Get(c.Request.Context(), keyPrefix+sid)
	if err != nil || !ok || raw == "" {
		return sid, &domain.WebSessionData{}
	}
	var data domain.WebSessionData
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return sid, &domain.WebSessionData{}
	}
	return sid, &data
}

func (m *Manager) Save(c *gin.Context, sid string, data *domain.WebSessionData) (string, error) {
	if sid == "" {
		sid = newSessionID()
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return sid, err
	}
	if err := m.store.Set(c.Request.Context(), keyPrefix+sid, string(raw), domain.SessionTTL); err != nil {
		return sid, err
	}
	m.setCookie(c, sid, int(domain.SessionTTL.Seconds()))
	return sid, nil
}

// Regenerate destroys the old session ID and issues a fresh session ID carrying data.
func (m *Manager) Regenerate(c *gin.Context, oldSID string, data *domain.WebSessionData) (string, error) {
	if oldSID != "" {
		_ = m.store.Delete(c.Request.Context(), keyPrefix+oldSID)
	}
	return m.Save(c, newSessionID(), data)
}

func (m *Manager) Destroy(c *gin.Context, sid string) {
	if sid != "" {
		_ = m.store.Delete(c.Request.Context(), keyPrefix+sid)
	}
	m.setCookie(c, "", -1)
}

func (m *Manager) SetFlash(ctx context.Context, c *gin.Context, sid string, data *domain.WebSessionData, kind, msg string) {
	switch kind {
	case "error":
		data.FlashError = msg
	case "success":
		data.FlashSuccess = msg
	default:
		data.FlashMessage = msg
	}
	_, _ = m.Save(c, sid, data)
}

func (m *Manager) setCookie(c *gin.Context, val string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(CookieName, val, maxAge, "/", "", m.cookieSecure, true)
}

func newSessionID() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
