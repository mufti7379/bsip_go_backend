package webtpl

import (
	"embed"
	"encoding/json"
	"html/template"
	"net/http"
	"strings"

	"bsip-backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

//go:embed templates/*.html
var templateFS embed.FS

const rendererCtxKey = "webtpl.renderer"

type Renderer struct {
	tpl *template.Template
}

func NewRenderer() (*Renderer, error) {
	t, err := template.New("").Funcs(template.FuncMap{
		"toJSON": func(v any) template.JS {
			b, err := json.Marshal(v)
			if err != nil {
				return template.JS("{}")
			}
			return template.JS(b)
		},
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Renderer{tpl: t}, nil
}

// Attach stores the Renderer in gin.Context so all web handlers can use Respond()
// without altering existing handler constructor signatures.
func Attach(r *Renderer) gin.HandlerFunc {
	return func(c *gin.Context) {
		if r != nil {
			c.Set(rendererCtxKey, r)
		}
		c.Next()
	}
}

func FromContext(c *gin.Context) *Renderer {
	if v, ok := c.Get(rendererCtxKey); ok {
		if r, ok := v.(*Renderer); ok {
			return r
		}
	}
	return nil
}

func (r *Renderer) WantsHTML(c *gin.Context) bool {
	if strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") {
		return false
	}
	accept := c.GetHeader("Accept")
	return strings.Contains(accept, "text/html") && !strings.Contains(accept, "application/json")
}

func (r *Renderer) Render(c *gin.Context, status int, name string, data any) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(status)
	if err := r.tpl.ExecuteTemplate(c.Writer, name, data); err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
	}
}

var viewToTemplate = map[string]string{
	"auth/login":           "auth_login.html",
	"auth/otp":             "auth_otp.html",
	"auth/forgot_password": "auth_forgot.html",
	"auth/reset_password":  "auth_reset.html",
	"errors/403":           "error_403.html",
	"admin/dashboard":      "dashboard.html",
}

// Respond performs content negotiation: renders embedded SSR HTML when the browser
// requests text/html (with CSRF token and session context automatically injected),
// and falls back to JSON for AJAX / API / automated contract tests.
func Respond(c *gin.Context, status int, payload gin.H) {
	r := FromContext(c)
	if r == nil || !r.WantsHTML(c) {
		c.JSON(status, payload)
		return
	}

	viewName, _ := payload["view"].(string)
	tplName, ok := viewToTemplate[viewName]
	if !ok {
		tplName = "admin_workspace.html"
	}

	data := make(gin.H, len(payload)+8)
	for k, v := range payload {
		data[k] = v
	}

	if csrfCookie, err := c.Cookie(middleware.CSRFCookieName); err == nil {
		data["csrf_token"] = csrfCookie
	} else {
		data["csrf_token"] = ""
	}
	data["current_path"] = c.Request.URL.Path

	if _, sess := middleware.GetWebSession(c); sess != nil {
		if _, exists := data["user_email"]; !exists {
			data["user_email"] = sess.Email
		}
		if _, exists := data["user_name"]; !exists {
			data["user_name"] = sess.NamaLengkap
		}
		if _, exists := data["role_id"]; !exists {
			data["role_id"] = sess.RoleID
		}
		if _, exists := data["flash_error"]; !exists && sess.FlashError != "" {
			data["flash_error"] = sess.FlashError
		}
		if _, exists := data["flash_message"]; !exists && sess.FlashMessage != "" {
			data["flash_message"] = sess.FlashMessage
		}
	}

	if _, exists := data["title"]; !exists || data["title"] == "" {
		data["title"] = "BSIP ETOS"
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		jsonBytes = []byte("{}")
	}
	data["payload_json"] = template.JS(jsonBytes)

	r.Render(c, status, tplName, data)
}
