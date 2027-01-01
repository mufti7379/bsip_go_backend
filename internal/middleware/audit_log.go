package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

const maxAuditJSONReadBytes = 32 * 1024
const maxAuditStoredPayloadBytes = 8 * 1024

var auditExcludedExactPaths = map[string]bool{
	"/login":                               true,
	"/login/otp":                           true,
	"/login/otp/resend":                    true,
	"/forgot_password":                     true,
	"/reset_password":                      true,
	"/forgot_authenticator":                true,
	"/reset_authenticator":                 true,
	"/api/login":                           true,
	"/api/logout":                          true,
	"/api/heartbeat":                       true,
	"/dashboard/laporan/totalpenyetoran":   true,
	"/manage/import/preview/penyetoran":    true,
}

var auditSensitiveKeys = map[string]bool{
	"password":          true,
	"confirm_password":  true,
	"current_password":  true,
	"new_password":      true,
	"password_baru":     true,
	"password_lama":     true,
	"konfirmasi":        true,
	"etos_csrf_token":   true,
	"csrf_token":        true,
	"otp":               true,
	"otp_code":          true,
	"code":              true,
	"token":             true,
	"secret":            true,
	"refresh_token":     true,
	"authorization":     true,
}

// AuditLog automatically records every successful data-changing request across
// Web & Mobile endpoints into audit_logs, with sensitive fields redacted.
func AuditLog(repo repository.AuditLogRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		if repo == nil {
			c.Next()
			return
		}
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			c.Next()
			return
		}

		path := c.Request.URL.Path
		if isAuditExcludedPath(path) {
			c.Next()
			return
		}

		// Snapshot JSON body before handler consumes it (restore body cleanly).
		ct := strings.ToLower(c.GetHeader("Content-Type"))
		var jsonBodyMap map[string]any
		if strings.Contains(ct, "application/json") && c.Request.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxAuditJSONReadBytes+1))
			if err == nil {
				// Restore full stream (including any unread tail if larger than limit)
				c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), c.Request.Body))
				if len(raw) <= maxAuditJSONReadBytes {
					var m map[string]any
					if json.Unmarshal(raw, &m) == nil {
						jsonBodyMap = m
					}
				}
			}
		}

		c.Next()

		status := c.Writer.Status()
		if status < 200 || status >= 400 {
			return
		}

		// Determine authenticated actor (web session or mobile JWT BSU)
		actorType := ""
		var userID int64
		var roleID int
		var userName, userEmail, flashMsg string

		if _, sess := GetWebSession(c); sess != nil && (sess.UserID > 0 || sess.Email != "") {
			prevErr, _ := c.Get(WebPrevFlashErrCtxKey)
			prevMsg, _ := c.Get(WebPrevFlashMsgCtxKey)
			prevErrStr, _ := prevErr.(string)
			prevMsgStr, _ := prevMsg.(string)

			curErr := strings.TrimSpace(sess.FlashError)
			curMsg := strings.TrimSpace(sess.FlashMessage)
			// Skip failed web form mutations that set a new FlashError during this request
			if curErr != "" && curErr != strings.TrimSpace(prevErrStr) {
				return
			}
			actorType = "web"
			userID = sess.UserID
			roleID = sess.RoleID
			userName = sess.NamaLengkap
			userEmail = sess.Email
			if curMsg != "" && curMsg != strings.TrimSpace(prevMsgStr) {
				flashMsg = curMsg
			}
		} else if bsuID, bsuName, bsuEmail, ok := GetAuthBSUIdentity(c); ok {
			actorType = "mobile"
			userID = bsuID
			roleID = 0
			userName = bsuName
			userEmail = bsuEmail
		} else {
			return
		}

		// Collect sanitized form / JSON payload after handler parsed form/multipart
		payloadMap := collectSanitizedPayload(c, jsonBodyMap)
		routePattern := c.FullPath()
		if routePattern == "" {
			routePattern = path
		}

		module, action, entityID, summary := classifyAuditEvent(routePattern, c, payloadMap, flashMsg)
		payloadStr := encodeCompactAuditJSON(payloadMap)

		entry := &domain.AuditLog{
			CreatedAt:   time.Now(),
			ActorType:   actorType,
			UserID:      userID,
			RoleID:      roleID,
			UserName:    userName,
			UserEmail:   userEmail,
			Module:      module,
			Action:      action,
			EntityID:    entityID,
			Summary:     summary,
			Method:      c.Request.Method,
			Path:        path,
			StatusCode:  status,
			IPAddress:   c.ClientIP(),
			UserAgent:   c.Request.UserAgent(),
			PayloadJSON: payloadStr,
		}

		insCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := repo.Insert(insCtx, entry); err != nil {
			slog.Warn("audit_log insert failed", "route", routePattern, "error", err)
		}
	}
}

func isAuditExcludedPath(path string) bool {
	if auditExcludedExactPaths[path] {
		return true
	}
	if strings.HasPrefix(path, "/dashboard/laporan/queue_export_pdf/") {
		return true
	}
	return false
}

func collectSanitizedPayload(c *gin.Context, jsonBody map[string]any) map[string]any {
	out := make(map[string]any)
	if len(jsonBody) > 0 {
		for k, v := range sanitizeMap(jsonBody) {
			out[k] = v
		}
	}

	// Capture URL-encoded or multipart form values
	var vals url.Values
	if c.Request.MultipartForm != nil && len(c.Request.MultipartForm.Value) > 0 {
		vals = url.Values(c.Request.MultipartForm.Value)
		if len(c.Request.MultipartForm.File) > 0 {
			files := make([]string, 0)
			for field, fhs := range c.Request.MultipartForm.File {
				for _, fh := range fhs {
					if fh != nil && fh.Filename != "" {
						files = append(files, field+":"+fh.Filename)
					}
				}
			}
			if len(files) > 0 {
				out["_files"] = files
			}
		}
	} else if len(c.Request.PostForm) > 0 {
		vals = c.Request.PostForm
	} else if len(c.Request.Form) > 0 {
		vals = c.Request.Form
	}

	for k, list := range vals {
		if isSensitiveAuditKey(k) {
			continue
		}
		if len(list) == 1 {
			out[k] = list[0]
		} else if len(list) > 1 {
			out[k] = list
		}
	}
	return out
}

func sanitizeMap(m map[string]any) map[string]any {
	clean := make(map[string]any, len(m))
	for k, v := range m {
		if isSensitiveAuditKey(k) {
			continue
		}
		switch typed := v.(type) {
		case map[string]any:
			clean[k] = sanitizeMap(typed)
		default:
			clean[k] = v
		}
	}
	return clean
}

func isSensitiveAuditKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	if auditSensitiveKeys[lk] {
		return true
	}
	return strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.Contains(lk, "csrf")
}

func payloadStrVal(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprintf("%v", v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func payloadIDCount(m map[string]any) int {
	for _, k := range []string{"ids[]", "ids"} {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case []string:
			return len(x)
		case string:
			parts := strings.Split(x, ",")
			n := 0
			for _, p := range parts {
				if strings.TrimSpace(p) != "" {
					n++
				}
			}
			return n
		}
	}
	return 0
}

func isUpdateByID(m map[string]any) (bool, string) {
	id := payloadStrVal(m, "id")
	if id != "" && id != "0" {
		return true, id
	}
	return false, ""
}

func classifyAuditEvent(route string, c *gin.Context, p map[string]any, flashMsg string) (module, action, entityID, summary string) {
	paramID := strings.TrimSpace(c.Param("id"))
	entityID = paramID

	switch route {
	// Master BSU
	case "/manage/bsu/save":
		module = "Master BSU"
		name := payloadStrVal(p, "nama_bsu")
		if upd, id := isUpdateByID(p); upd {
			action = "UPDATE"
			entityID = id
			summary = fmt.Sprintf("Mengubah data BSU #%s (%s)", id, name)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah BSU baru (%s)", name)
		}
	case "/manage/bsu/activate/:id":
		module, action = "Master BSU", "ACTIVATE"
		summary = fmt.Sprintf("Mengaktifkan BSU #%s", paramID)
	case "/manage/bsu/deactivate/:id":
		module, action = "Master BSU", "DEACTIVATE"
		summary = fmt.Sprintf("Menonaktifkan BSU #%s", paramID)
	case "/manage/bsu/bulk-status":
		module = "Master BSU"
		act := strings.ToLower(payloadStrVal(p, "action"))
		cnt := payloadIDCount(p)
		if act == "activate" {
			action = "BULK_ACTIVATE"
			summary = fmt.Sprintf("Mengaktifkan massal %d BSU", cnt)
		} else {
			action = "BULK_DEACTIVATE"
			summary = fmt.Sprintf("Menonaktifkan massal %d BSU", cnt)
		}
		if cnt > 0 {
			entityID = fmt.Sprintf("%d items", cnt)
		}
	case "/manage/bsu/delete/:id":
		module, action = "Master BSU", "DELETE"
		summary = fmt.Sprintf("Menghapus permanen BSU #%s", paramID)

	// Banner Mobile
	case "/manage/banner/save":
		module = "Banner Mobile"
		title := payloadStrVal(p, "judul", "title")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah banner #%s (%s)", id, title)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah banner baru (%s)", title)
		}
	case "/manage/banner/activate/:id":
		module, action = "Banner Mobile", "ACTIVATE"
		summary = fmt.Sprintf("Mengaktifkan banner #%s", paramID)
	case "/manage/banner/deactivate/:id":
		module, action = "Banner Mobile", "DEACTIVATE"
		summary = fmt.Sprintf("Menonaktifkan banner #%s", paramID)
	case "/manage/banner/delete/:id":
		module, action = "Banner Mobile", "DELETE"
		summary = fmt.Sprintf("Menghapus banner #%s", paramID)

	// Master Pengguna: Koorlap, Pengurus, Lapak
	case "/manage/pengguna/koorlap/save":
		module = "Koorlap"
		name := payloadStrVal(p, "nama_korlap")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah data Koorlap #%s (%s)", id, name)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah Koorlap baru (%s)", name)
		}
	case "/manage/pengguna/koorlap/delete/:id":
		module, action = "Koorlap", "DELETE"
		summary = fmt.Sprintf("Menghapus Koorlap #%s", paramID)

	case "/manage/pengguna/pengurus/save":
		module = "Pengurus Pusat"
		name := payloadStrVal(p, "nama_pengurus", "nama")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah data Pengurus #%s (%s)", id, name)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah Pengurus baru (%s)", name)
		}
	case "/manage/pengguna/pengurus/delete/:id":
		module, action = "Pengurus Pusat", "DELETE"
		summary = fmt.Sprintf("Menghapus Pengurus #%s", paramID)

	case "/manage/pengguna/lapak/save":
		module = "Lapak"
		name := payloadStrVal(p, "nama_lapak")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah data Lapak #%s (%s)", id, name)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah Lapak baru (%s)", name)
		}
	case "/manage/pengguna/lapak/delete/:id":
		module, action = "Lapak", "DELETE"
		summary = fmt.Sprintf("Menghapus Lapak #%s", paramID)

	// Peta Lokasi BSU
	case "/manage/peta/save":
		module, action = "Peta Lokasi BSU", "CREATE"
		summary = fmt.Sprintf("Menambah titik lokasi BSU (%s)", payloadStrVal(p, "nama_bsu"))
	case "/manage/peta/update/:id":
		module, action = "Peta Lokasi BSU", "UPDATE"
		summary = fmt.Sprintf("Mengubah titik lokasi BSU #%s (%s)", paramID, payloadStrVal(p, "nama_bsu"))
	case "/manage/peta/delete/:id":
		module, action = "Peta Lokasi BSU", "DELETE"
		summary = fmt.Sprintf("Menghapus titik lokasi BSU #%s", paramID)

	// Kalender Kegiatan
	case "/manage/kalender/save_event":
		module = "Kalender Kegiatan"
		title := payloadStrVal(p, "title")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah kegiatan kalender #%s (%s)", id, title)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah kegiatan kalender (%s)", title)
		}
	case "/manage/kalender/delete_event":
		module, action = "Kalender Kegiatan", "DELETE"
		entityID = payloadStrVal(p, "id")
		summary = fmt.Sprintf("Menghapus kegiatan kalender #%s", entityID)

	// Koreksi Penyetoran
	case "/dashboard/laporan/update_penyetoran/:id":
		module, action = "Penyetoran Sampah", "UPDATE"
		summary = fmt.Sprintf("Mengubah header penyetoran #%s (tgl: %s)", paramID, payloadStrVal(p, "tgl_penimbangan"))
	case "/dashboard/laporan/update_detail_penyetoran/:id":
		module, action = "Penyetoran Sampah", "UPDATE"
		summary = fmt.Sprintf("Mengubah detail item penyetoran #%s (berat: %s kg, harga: %s)", paramID, payloadStrVal(p, "berat"), payloadStrVal(p, "harga_saat_ini"))
	case "/dashboard/laporan/add_detail_penyetoran/:id":
		module, action = "Penyetoran Sampah", "CREATE"
		summary = fmt.Sprintf("Menambah item sampah ke penyetoran #%s", paramID)
	case "/dashboard/laporan/delete_detail_penyetoran/:id":
		module, action = "Penyetoran Sampah", "DELETE"
		summary = fmt.Sprintf("Menghapus item detail penyetoran #%s", paramID)
	case "/dashboard/laporan/delete_penyetoran/:id":
		module, action = "Penyetoran Sampah", "DELETE"
		summary = fmt.Sprintf("Menghapus transaksi penyetoran #%s", paramID)

	// Import Excel
	case "/manage/import/confirm/penyetoran", "/manage/import/penyetoran":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data penyetoran sampah"
	case "/manage/import/bsu":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data Master BSU"
	case "/manage/import/koorlap":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data Koorlap"
	case "/manage/import/pengurus":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data Pengurus Pusat"
	case "/manage/import/lapak":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data Lapak"
	case "/system/users/import":
		module, action = "Import Excel", "IMPORT"
		summary = "Import Excel data User Sistem"

	// System (Role, Access, Users)
	case "/system/role":
		module, action = "Role & Hak Akses", "CREATE"
		summary = fmt.Sprintf("Menambah role baru (%s)", payloadStrVal(p, "role"))
	case "/system/role/edit/:id":
		module, action = "Role & Hak Akses", "UPDATE"
		summary = fmt.Sprintf("Mengubah nama role #%s (%s)", paramID, payloadStrVal(p, "role"))
	case "/system/role/delete/:id":
		module, action = "Role & Hak Akses", "DELETE"
		summary = fmt.Sprintf("Menghapus role #%s", paramID)
	case "/system/role/change-access", "/system/role/change-submenu-access":
		module, action = "Role & Hak Akses", "ACCESS"
		entityID = payloadStrVal(p, "roleId", "role_id")
		summary = fmt.Sprintf("Mengubah hak akses menu/submenu untuk Role #%s", entityID)
	case "/system/users/save":
		module = "User Sistem"
		email := payloadStrVal(p, "email")
		if upd, id := isUpdateByID(p); upd {
			action, entityID = "UPDATE", id
			summary = fmt.Sprintf("Mengubah data user sistem #%s (%s)", id, email)
		} else {
			action = "CREATE"
			summary = fmt.Sprintf("Menambah user sistem baru (%s)", email)
		}
	case "/system/users/delete/:id":
		module, action = "User Sistem", "DELETE"
		summary = fmt.Sprintf("Menghapus user sistem #%s", paramID)

	// Profil & Perangkat
	case "/profile":
		module, action = "Profil & Akun", "UPDATE"
		summary = "Memperbarui profil akun sendiri"
	case "/profile/authenticator/reset":
		module, action = "Profil & Akun", "RESET"
		summary = "Mereset Google/Microsoft Authenticator"
	case "/profile/devices/revoke/:id":
		module, action = "Profil & Akun", "REVOKE"
		summary = fmt.Sprintf("Memutus sesi perangkat #%s", paramID)

	// Mobile BSU Mutations
	case "/api/harga":
		module, action = "Mobile BSU", "UPDATE"
		entityID = payloadStrVal(p, "id_bsu")
		summary = "Memperbarui daftar harga sampah harian dari aplikasi mobile"
	case "/api/laporan":
		module, action = "Mobile BSU", "CREATE"
		summary = "Mengirim laporan penimbangan sampah dari aplikasi mobile"
	case "/api/profile":
		module, action = "Mobile BSU", "UPDATE"
		summary = "Memperbarui profil BSU dari aplikasi mobile"
	case "/api/profile/password":
		module, action = "Mobile BSU", "UPDATE"
		summary = "Mengubah password BSU dari aplikasi mobile"

	default:
		module = "Lainnya"
		action = c.Request.Method
		summary = fmt.Sprintf("%s %s", c.Request.Method, route)
	}

	if flashMsg != "" && !strings.Contains(summary, flashMsg) {
		if len(summary)+len(flashMsg)+3 <= 255 {
			summary = summary + " — " + flashMsg
		}
	}
	return module, action, entityID, summary
}

func encodeCompactAuditJSON(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	if len(raw) <= maxAuditStoredPayloadBytes {
		return string(raw)
	}
	truncated := map[string]any{
		"_truncated": true,
		"_size":      len(raw),
		"_preview":   string(raw[:maxAuditStoredPayloadBytes-128]) + "...",
	}
	b, _ := json.Marshal(truncated)
	return string(b)
}
