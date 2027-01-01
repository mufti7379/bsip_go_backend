package webtpl

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"

	"github.com/gin-gonic/gin"
)

//go:embed templates/*.html
var templateFS embed.FS

const (
	rendererCtxKey = "webtpl.renderer"
	rbacCtxKey     = "webtpl.rbac"
	storageCtxKey  = "webtpl.storage"
	masterCtxKey   = "webtpl.master"
)

type Renderer struct {
	tpl *template.Template
}

var (
	hariID  = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	bulanID = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
)

func formatIndonesianNumber(v any, decimals int) string {
	var f float64
	switch n := v.(type) {
	case int:
		f = float64(n)
	case int64:
		f = float64(n)
	case float64:
		f = n
	case float32:
		f = float64(n)
	default:
		f = 0
	}
	return repository.FormatIDNumber(f, decimals)
}

func renderDeltaHTML(p *float64) template.HTML {
	if p == nil {
		return template.HTML(`<span class="db-delta" title="Periode yang sama bulan lalu masih kosong">Belum ada pembanding</span>`)
	}
	val := *p
	naik := val >= 0
	cls := "down"
	icon := "ri-arrow-down-line"
	prefix := "Turun "
	if naik {
		cls = "up"
		icon = "ri-arrow-up-line"
		prefix = "Naik "
	}
	angka := repository.FormatIDNumber(math.Abs(val), 1)
	return template.HTML(fmt.Sprintf(`<span class="db-delta %s"><i class="%s"></i>%s%s%%</span>`, cls, icon, prefix, angka))
}

func normalizePath(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || u == "#" {
		return "#"
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "/") {
		return u
	}
	return "/" + u
}

func isActiveURL(itemURL, currentPath string) bool {
	if itemURL == "" || itemURL == "#" {
		return false
	}
	normItem := strings.Trim(itemURL, "/")
	normCur := strings.Trim(currentPath, "/")
	return normItem == normCur
}

func hasActiveChild(items []domain.SubMenu, currentPath string) bool {
	for _, it := range items {
		if isActiveURL(it.URL, currentPath) || hasActiveChild(it.Children, currentPath) {
			return true
		}
	}
	return false
}

func isOnline5m(lastActive *string) bool {
	if lastActive == nil || strings.TrimSpace(*lastActive) == "" {
		return false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", *lastActive, time.Local)
	if err != nil {
		return false
	}
	return time.Since(t) <= 5*time.Minute
}

func formatDateDMY(iso string) string {
	if strings.TrimSpace(iso) == "" {
		return "-"
	}
	if t, err := time.Parse("2006-01-02", iso[:min(len(iso), 10)]); err == nil {
		return t.Format("02/01/2006")
	}
	return iso
}

func firstInitial(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "U"
	}
	r := []rune(name)
	return strings.ToUpper(string(r[0]))
}

func NewRenderer() (*Renderer, error) {
	funcs := template.FuncMap{
		"toJSON": func(v any) template.JS {
			b, err := json.Marshal(v)
			if err != nil {
				return template.JS("{}")
			}
			return template.JS(b)
		},
		"fmtID":          formatIndonesianNumber,
		"deltaHTML":      renderDeltaHTML,
		"urlPath":        normalizePath,
		"isActiveURL":    isActiveURL,
		"hasActiveChild": hasActiveChild,
		"isOnline":       isOnline5m,
		"fmtDateDMY":     formatDateDMY,
		"firstInitial":   firstInitial,
		"dict": func(pairs ...any) map[string]any {
			m := make(map[string]any, len(pairs)/2)
			for i := 0; i+1 < len(pairs); i += 2 {
				if k, ok := pairs[i].(string); ok {
					m[k] = pairs[i+1]
				}
			}
			return m
		},
		"yearNow": func() int { return time.Now().Year() },
		"inc":     func(i int) int { return i + 1 },
		"mul":     func(a, b int) int { return a * b },
		"safeDataURI": func(s string) template.URL {
			if strings.HasPrefix(s, "data:image/png;base64,") {
				return template.URL(s)
			}
			return ""
		},
	}
	t, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Renderer{tpl: t}, nil
}

// Attach stores the Renderer, RBAC repo, Storage service, and Master repo in gin.Context
// so all web handlers can render full CI4-themed SSR pages with live DB sidebar menus,
// cascading wilayah dropdowns, and resolved R2/local image URLs.
func Attach(r *Renderer, rbac repository.RBACRepository, store storage.Service, master ...repository.MasterRepository) gin.HandlerFunc {
	var m repository.MasterRepository
	if len(master) > 0 {
		m = master[0]
	}
	return func(c *gin.Context) {
		if r != nil {
			c.Set(rendererCtxKey, r)
		}
		if rbac != nil {
			c.Set(rbacCtxKey, rbac)
		}
		if store != nil {
			c.Set(storageCtxKey, store)
		}
		if m != nil {
			c.Set(masterCtxKey, m)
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
	"auth/login":                "auth_login.html",
	"auth/otp":                  "auth_otp.html",
	"auth/forgot_password":      "auth_forgot.html",
	"auth/reset_password":       "auth_reset.html",
	"auth/forgot_authenticator": "auth_forgot_authenticator.html",
	"auth/reset_authenticator":  "auth_reset_authenticator.html",
	"errors/403":           "error_403.html",
	"admin/dashboard":      "dashboard.html",
	"admin/maps_view":      "maps_view.html",
	"admin/masterbsu":      "master_bsu.html",
	"admin/banner":         "banner.html",
	"admin/koorlap":        "koorlap.html",
	"admin/pengurus":       "pengurus.html",
	"admin/lapak":          "lapak.html",
	"admin/kalender":       "kalender.html",
	"admin/profile":        "profile.html",
	"admin/devices":        "devices.html",
	"admin/role":           "role.html",
	"admin/role_access":    "role_access.html",
	"admin/menu":           "menu.html",
	"admin/submenu":        "submenu.html",
	"admin/user_list":      "user_list.html",
	"admin/audit_logs":     "audit_logs.html",
}

func isModernPath(p string) bool {
	p = strings.TrimPrefix(p, "/")
	return strings.HasPrefix(p, "dashboard/laporan") ||
		strings.HasPrefix(p, "manage/pengguna") ||
		strings.HasPrefix(p, "manage/bsu") ||
		strings.HasPrefix(p, "dashboard/peta")
}

func fallbackSidebarForRole(roleID int) []domain.SidebarGroup {
	laporan := []domain.SubMenu{
		{Title: "Total Penyetoran", URL: "dashboard/laporan/totalpenyetoran", Icon: "ri-file-list-3-line"},
		{Title: "Rekap Jenis Sampah", URL: "dashboard/laporan/jenis_sampah", Icon: "ri-bar-chart-2-line"},
	}
	if roleID != domain.RoleUser {
		laporan = append(laporan,
			domain.SubMenu{Title: "Rekap BSU", URL: "dashboard/laporan/rekap_bsu", Icon: "ri-building-2-line"},
			domain.SubMenu{Title: "Rekap BSU Bulanan", URL: "dashboard/laporan/rekap_bsu_bulanan", Icon: "ri-calendar-check-line"},
			domain.SubMenu{Title: "Rekap Item Sampah", URL: "dashboard/laporan/rekap_item_sampah_bsu", Icon: "ri-recycle-line"},
			domain.SubMenu{Title: "Rekap RW", URL: "dashboard/laporan/rekap_rw", Icon: "ri-community-line"},
			domain.SubMenu{Title: "Rekap Kecamatan", URL: "dashboard/laporan/rekap_kecamatan", Icon: "ri-map-2-line"},
		)
	}
	if roleID == domain.RoleSuperAdmin || roleID == domain.RoleAdmin {
		laporan = append(laporan, domain.SubMenu{Title: "Rekap Lapak", URL: "dashboard/laporan/rekap_lapak", Icon: "ri-store-2-line"})
	}

	groups := []domain.SidebarGroup{
		{
			Menu: "Menu Utama", IsTitle: true,
			Submenu: []domain.SubMenu{
				{Title: "Dashboard", URL: "dashboard", Icon: "ri-dashboard-line"},
				{Title: "Kalender Kegiatan", URL: "dashboard/kalender", Icon: "ri-calendar-event-line"},
				{Title: "Peta Lokasi BSU", URL: "dashboard/peta", Icon: "ri-map-pin-2-line"},
				{Title: "Laporan", URL: "#", Icon: "ri-file-chart-line", Children: laporan},
			},
		},
	}

	if roleID == domain.RoleSuperAdmin || roleID == domain.RoleAdmin {
		groups = append(groups, domain.SidebarGroup{
			Menu: "Master Data", IsTitle: true,
			Submenu: []domain.SubMenu{
				{Title: "Data BSU", URL: "manage/bsu", Icon: "ri-home-7-line"},
				{Title: "Banner Mobile", URL: "manage/banner", Icon: "ri-image-2-line"},
				{Title: "Pengguna", URL: "#", Icon: "ri-team-line", Children: []domain.SubMenu{
					{Title: "Koorlap", URL: "manage/pengguna/koorlap", Icon: "ri-map-pin-user-line"},
					{Title: "Pengurus Pusat", URL: "manage/pengguna/pengurus", Icon: "ri-user-star-line"},
					{Title: "Lapak", URL: "manage/pengguna/lapak", Icon: "ri-store-2-line"},
				}},
			},
		})
	}

	if roleID == domain.RoleSuperAdmin {
		groups = append(groups, domain.SidebarGroup{
			Menu: "System", IsTitle: true,
			Submenu: []domain.SubMenu{
				{Title: "Role Management", URL: "system/role", Icon: "ri-shield-user-line"},
				{Title: "Menu", URL: "system/menu", Icon: "ri-menu-line"},
				{Title: "Submenu", URL: "system/submenu", Icon: "ri-list-check"},
				{Title: "User Sistem", URL: "system/users", Icon: "ri-user-settings-line"},
				{Title: "Log Perubahan Data", URL: "system/audit-logs", Icon: "ri-history-line"},
			},
		})
	}

	groups = append(groups, domain.SidebarGroup{
		Menu: "Akun", IsTitle: true,
		Submenu: []domain.SubMenu{
			{Title: "Profil Saya", URL: "profile", Icon: "ri-user-line"},
			{Title: "Kelola Perangkat", URL: "profile/devices", Icon: "ri-device-line"},
		},
	})
	return groups
}

// Respond performs content negotiation: renders full CI4-themed embedded SSR HTML when the browser
// requests text/html, and emits JSON for AJAX / API / automated contract tests.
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

	data := make(gin.H, len(payload)+16)
	for k, v := range payload {
		data[k] = v
	}

	if tok, ok := c.Get(middleware.CSRFTokCtxKey); ok && tok != "" {
		data["csrf_token"] = tok
	} else if csrfCookie, err := c.Cookie(middleware.CSRFCookieName); err == nil {
		data["csrf_token"] = csrfCookie
	} else {
		data["csrf_token"] = ""
	}
	data["csrf_field_name"] = middleware.CSRFFormField
	data["current_path"] = c.Request.URL.Path
	data["is_modern"] = isModernPath(c.Request.URL.Path)

	now := time.Now()
	data["tanggal_indo"] = fmt.Sprintf("%s, %d %s %d", hariID[int(now.Weekday())], now.Day(), bulanID[int(now.Month())-1], now.Year())

	var store storage.Service
	if sv, ok := c.Get(storageCtxKey); ok {
		store, _ = sv.(storage.Service)
	}

	if sid, sess := middleware.GetWebSession(c); sess != nil {
		if _, exists := data["user_email"]; !exists {
			data["user_email"] = sess.Email
		}
		if _, exists := data["user_name"]; !exists || data["user_name"] == "" {
			data["user_name"] = sess.NamaLengkap
		}
		data["user_jabatan"] = sess.Jabatan
		data["role_id"] = sess.RoleID

		firstName := ""
		if parts := strings.Fields(sess.NamaLengkap); len(parts) > 0 {
			firstName = parts[0]
		}
		data["nama_depan"] = firstName

		if sess.Foto != "" && store != nil {
			data["user_foto_url"] = store.ResolveImageURL(c.Request.Context(), "user", sess.Foto)
		} else {
			data["user_foto_url"] = ""
		}

		hadFlash := false
		if sess.FlashError != "" {
			if _, exists := data["flash_error"]; !exists {
				data["flash_error"] = sess.FlashError
			}
			sess.FlashError = ""
			hadFlash = true
		}
		if sess.FlashMessage != "" {
			if _, exists := data["flash_message"]; !exists {
				data["flash_message"] = sess.FlashMessage
			}
			sess.FlashMessage = ""
			hadFlash = true
		}
		if sess.FlashSuccess != "" {
			if _, exists := data["flash_success"]; !exists {
				data["flash_success"] = sess.FlashSuccess
			}
			sess.FlashSuccess = ""
			hadFlash = true
		}
		if hadFlash {
			if sessMgr := middleware.GetWebSessionManager(c); sessMgr != nil && sid != "" {
				_, _ = sessMgr.Save(c, sid, sess)
			}
		}

		// Populate DB-driven sidebar tree if not already provided or empty
		hasSidebar := false
		if sb, ok := data["sidebar"].([]domain.SidebarGroup); ok && len(sb) > 0 {
			hasSidebar = true
		}
		if !hasSidebar {
			if rv, ok := c.Get(rbacCtxKey); ok {
				if rbac, ok := rv.(repository.RBACRepository); ok && rbac != nil {
					if tree, err := rbac.GetSidebarTree(c.Request.Context(), sess.RoleID); err == nil && len(tree) > 0 {
						data["sidebar"] = tree
						hasSidebar = true
					}
				}
			}
		}
		if !hasSidebar {
			data["sidebar"] = fallbackSidebarForRole(sess.RoleID)
		}
		if sb, ok := data["sidebar"].([]domain.SidebarGroup); ok {
			data["sidebar"] = enforceAuditLogSidebar(sb, sess.RoleID)
		}
	}

	// Enrich Dashboard specific helpers (tahun_list + bukti_url)
	if viewName == "admin/dashboard" {
		if bul, ok := data["bulanan"].([]repository.StatistikBulananItem); ok {
			yearSet := make(map[int]struct{})
			for _, b := range bul {
				if b.Tahun > 0 {
					yearSet[b.Tahun] = struct{}{}
				}
			}
			years := make([]int, 0, len(yearSet))
			for y := range yearSet {
				years = append(years, y)
			}
			sort.Sort(sort.Reverse(sort.IntSlice(years)))
			data["tahun_list"] = years
		}
		if akt, ok := data["aktivitas"].([]repository.AktivitasRow); ok && store != nil {
			for i := range akt {
				if akt[i].BuktiFoto != nil && *akt[i].BuktiFoto != "" {
					akt[i].BuktiURL = store.ResolveImageURL(c.Request.Context(), "bukti", *akt[i].BuktiFoto)
				}
			}
			data["aktivitas"] = akt
		}
	}

	// Inject cascading wilayah/BSU filter options for Report views
	if strings.HasPrefix(viewName, "admin/rekap") || viewName == "admin/totalpenyetoran" {
		type wilayahOpt struct {
			ID        int64  `json:"id"`
			NamaBSU   string `json:"nama_bsu"`
			Kecamatan string `json:"kecamatan"`
			Kelurahan string `json:"kelurahan"`
			RW        string `json:"rw"`
		}
		opts := make([]wilayahOpt, 0)
		if mv, ok := c.Get(masterCtxKey); ok {
			if mRepo, ok := mv.(repository.MasterRepository); ok && mRepo != nil {
				if bsus, err := mRepo.ListBSUWithPenimbangan(c.Request.Context()); err == nil {
					for _, b := range bsus {
						opts = append(opts, wilayahOpt{
							ID: b.ID, NamaBSU: b.NamaBSU,
							Kecamatan: b.NamaKecamatan, Kelurahan: b.NamaKelurahan, RW: b.NamaRW,
						})
					}
				}
			}
		}
		data["wilayah_options"] = opts
	}

	if _, exists := data["title"]; !exists || data["title"] == "" {
		data["title"] = "BSIP Controller"
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		jsonBytes = []byte("{}")
	}
	data["payload_json"] = template.JS(jsonBytes)

	r.Render(c, status, tplName, data)
}

const auditLogSidebarURL = "system/audit-logs"

// enforceAuditLogSidebar guarantees that "Log Perubahan Data" appears in the sidebar
// exclusively for Role 1 (Super Admin), even when menus come from the DB user_sub_menu table.
func enforceAuditLogSidebar(groups []domain.SidebarGroup, roleID int) []domain.SidebarGroup {
	if roleID != domain.RoleSuperAdmin {
		out := make([]domain.SidebarGroup, 0, len(groups))
		for _, g := range groups {
			filtered := make([]domain.SubMenu, 0, len(g.Submenu))
			for _, sm := range g.Submenu {
				if strings.TrimPrefix(sm.URL, "/") == auditLogSidebarURL {
					continue
				}
				if len(sm.Children) > 0 {
					children := make([]domain.SubMenu, 0, len(sm.Children))
					for _, ch := range sm.Children {
						if strings.TrimPrefix(ch.URL, "/") == auditLogSidebarURL {
							continue
						}
						children = append(children, ch)
					}
					sm.Children = children
				}
				filtered = append(filtered, sm)
			}
			g.Submenu = filtered
			out = append(out, g)
		}
		return out
	}

	// Super Admin: check if already present anywhere in sidebar
	for _, g := range groups {
		for _, sm := range g.Submenu {
			if strings.TrimPrefix(sm.URL, "/") == auditLogSidebarURL {
				return groups
			}
			for _, ch := range sm.Children {
				if strings.TrimPrefix(ch.URL, "/") == auditLogSidebarURL {
					return groups
				}
			}
		}
	}

	auditItem := domain.SubMenu{
		Title: "Log Perubahan Data",
		URL:   auditLogSidebarURL,
		Icon:  "ri-history-line",
	}

	out := make([]domain.SidebarGroup, len(groups))
	copy(out, groups)
	for i := range out {
		if strings.EqualFold(strings.TrimSpace(out[i].Menu), "System") ||
			strings.EqualFold(strings.TrimSpace(out[i].Menu), "Sistem") {
			sub := make([]domain.SubMenu, len(out[i].Submenu), len(out[i].Submenu)+1)
			copy(sub, out[i].Submenu)
			sub = append(sub, auditItem)
			out[i].Submenu = sub
			return out
		}
	}
	return append(out, domain.SidebarGroup{
		Menu:    "System",
		IsTitle: true,
		Submenu: []domain.SubMenu{auditItem},
	})
}
