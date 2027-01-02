package web

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type MasterPenggunaHandler struct {
	svc     *service.MasterService
	rbacSvc *service.RBACService
	repo    repository.MasterRepository
	sessMgr *session.Manager
	dashSvc *service.DashboardService
}

func NewMasterPenggunaHandler(
	svc *service.MasterService,
	rbacSvc *service.RBACService,
	repo repository.MasterRepository,
	sessMgr *session.Manager,
) *MasterPenggunaHandler {
	return &MasterPenggunaHandler{svc: svc, rbacSvc: rbacSvc, repo: repo, sessMgr: sessMgr}
}

func (h *MasterPenggunaHandler) WithDashboardService(d *service.DashboardService) *MasterPenggunaHandler {
	h.dashSvc = d
	return h
}

func (h *MasterPenggunaHandler) enrichDashboardStats(ctx context.Context, data gin.H) {
	labels := make([]string, 0)
	values := make([]float64, 0)
	if h.dashSvc != nil {
		if p, err := h.dashSvc.GetDashboard(ctx); err == nil && p != nil {
			data["counts"] = p.Counts
			data["total_berat"] = p.TotalBerat
			data["akt"] = p.Akt
			for _, b := range p.Bulanan {
				labels = append(labels, b.Label)
				values = append(values, b.TotalKg)
			}
		}
	}
	if _, ok := data["counts"]; !ok {
		data["counts"] = repository.OverviewCounts{}
		data["total_berat"] = float64(0)
		data["akt"] = repository.AktivitasCounts{}
	}
	data["chart_labels"] = labels
	data["chart_data"] = values
}

// ---------- Koorlap ----------

func (h *MasterPenggunaHandler) KoorlapList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListKorlap(c.Request.Context())
	korwils, _ := h.repo.ListKorwil(c.Request.Context())
	payload := gin.H{
		"view":        "admin/koorlap",
		"title":       "Kordinator Lapangan",
		"koorlap":     rows,
		"list_korwil": korwils,
		"can_mutate":  sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	}
	h.enrichDashboardStats(c.Request.Context(), payload)
	webtpl.Respond(c, http.StatusOK, payload)
}

func (h *MasterPenggunaHandler) GetKoorlap(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetKorlap(c.Request.Context(), id)
	c.JSON(http.StatusOK, row)
}

func (h *MasterPenggunaHandler) SaveKoorlap(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	action := "c"
	if id > 0 {
		action = "u"
	}
	if h.rbacSvc != nil {
		if ok, _ := h.rbacSvc.CheckAction(c.Request.Context(), sess.RoleID, "manage/pengguna/koorlap", action); !ok {
			sess.FlashError = "Akses ditolak! Anda tidak memiliki izin untuk menambah atau mengubah data Koordinator."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/forbidden")
			return
		}
	}
	idKorwil, _ := strconv.ParseInt(c.PostForm("id_korwil"), 10, 64)
	msg, err := h.svc.SaveKorlap(c.Request.Context(), id, idKorwil, c.PostForm("nama_korlap"), c.PostForm("nama_kelurahan"))
	if err != nil {
		sess.FlashError = msg
	} else {
		sess.FlashMessage = msg
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/koorlap")
}

func (h *MasterPenggunaHandler) DeleteKoorlap(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	if h.rbacSvc != nil {
		if ok, _ := h.rbacSvc.CheckAction(c.Request.Context(), sess.RoleID, "manage/pengguna/koorlap", "d"); !ok {
			sess.FlashError = "Akses ditolak! Anda tidak memiliki izin untuk menghapus data Koordinator."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/forbidden")
			return
		}
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.DeleteKorlap(c.Request.Context(), id); err != nil {
		slog.Error("delete korlap failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus data Koordinator."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data berhasil dihapus!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/koorlap")
}

// ---------- Pengurus ----------

func (h *MasterPenggunaHandler) PengurusList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListPengurus(c.Request.Context())
	payload := gin.H{
		"view":       "admin/pengurus",
		"title":      "Manajemen Pengurus Pusat",
		"pengurus":   rows,
		"can_mutate": sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	}
	h.enrichDashboardStats(c.Request.Context(), payload)
	webtpl.Respond(c, http.StatusOK, payload)
}

func (h *MasterPenggunaHandler) GetPengurus(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetPengurus(c.Request.Context(), id)
	c.JSON(http.StatusOK, row)
}

func (h *MasterPenggunaHandler) SavePengurus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	if err := h.repo.SavePengurus(c.Request.Context(), &domain.Pengurus{
		ID:           id,
		NIP:          c.PostForm("nip"),
		NamaPengurus: c.PostForm("nama_pengurus"),
		Jabatan:      c.PostForm("jabatan"),
	}); err != nil {
		slog.Error("save pengurus failed", "id", id, "error", err)
		sess.FlashError = "Gagal menyimpan data Pengurus."
		sess.FlashMessage = ""
	} else if id > 0 {
		sess.FlashMessage = "Data Pengurus berhasil diperbarui!"
		sess.FlashError = ""
	} else {
		sess.FlashMessage = "Data Pengurus baru berhasil ditambahkan!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
}

func (h *MasterPenggunaHandler) DeletePengurus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.DeletePengurus(c.Request.Context(), id); err != nil {
		slog.Error("delete pengurus failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus data Pengurus."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data pengurus berhasil dihapus!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
}

// ---------- Lapak ----------

func (h *MasterPenggunaHandler) LapakList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListLapak(c.Request.Context())
	korwils, _ := h.repo.ListKorwil(c.Request.Context())
	payload := gin.H{
		"view":        "admin/lapak",
		"title":       "Manajemen Lapak",
		"lapak":       rows,
		"list_korwil": korwils,
		"can_mutate":  sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	}
	h.enrichDashboardStats(c.Request.Context(), payload)
	webtpl.Respond(c, http.StatusOK, payload)
}

func (h *MasterPenggunaHandler) GetLapak(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetLapak(c.Request.Context(), id)
	c.JSON(http.StatusOK, row)
}

func (h *MasterPenggunaHandler) SaveLapak(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	idKorwil, _ := strconv.ParseInt(c.PostForm("id_korwil"), 10, 64)
	msg, err := h.svc.SaveLapak(
		c.Request.Context(),
		id,
		c.PostForm("nama_lapak"),
		c.PostForm("alamat_lapak"),
		idKorwil,
		c.PostForm("tipe_lapak"),
	)
	if err != nil {
		sess.FlashError = msg
	} else {
		sess.FlashMessage = msg
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/lapak")
}

func (h *MasterPenggunaHandler) DeleteLapak(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.DeleteLapak(c.Request.Context(), id); err != nil {
		slog.Error("delete lapak failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus data lapak (pastikan tidak ada transaksi terkait)."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data lapak berhasil dihapus!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/lapak")
}
