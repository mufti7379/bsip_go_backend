package web

import (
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
}

func NewMasterPenggunaHandler(
	svc *service.MasterService,
	rbacSvc *service.RBACService,
	repo repository.MasterRepository,
	sessMgr *session.Manager,
) *MasterPenggunaHandler {
	return &MasterPenggunaHandler{svc: svc, rbacSvc: rbacSvc, repo: repo, sessMgr: sessMgr}
}

// ---------- Koorlap ----------

func (h *MasterPenggunaHandler) KoorlapList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListKorlap(c.Request.Context())
	korwils, _ := h.repo.ListKorwil(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":        "admin/koorlap",
		"title":       "Kordinator Lapangan",
		"koorlap":     rows,
		"list_korwil": korwils,
		"can_mutate":  sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	})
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
	_ = h.repo.DeleteKorlap(c.Request.Context(), id)
	sess.FlashMessage = "Data berhasil dihapus!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/koorlap")
}

// ---------- Pengurus ----------

func (h *MasterPenggunaHandler) PengurusList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListPengurus(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":       "admin/pengurus",
		"title":      "Manajemen Pengurus Pusat",
		"pengurus":   rows,
		"can_mutate": sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	})
}

func (h *MasterPenggunaHandler) GetPengurus(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetPengurus(c.Request.Context(), id)
	c.JSON(http.StatusOK, row)
}

func (h *MasterPenggunaHandler) SavePengurus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	_ = h.repo.SavePengurus(c.Request.Context(), &domain.Pengurus{
		ID:           id,
		NIP:          c.PostForm("nip"),
		NamaPengurus: c.PostForm("nama_pengurus"),
		Jabatan:      c.PostForm("jabatan"),
	})
	if id > 0 {
		sess.FlashMessage = "Data Pengurus berhasil diperbarui!"
	} else {
		sess.FlashMessage = "Data Pengurus baru berhasil ditambahkan!"
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
}

func (h *MasterPenggunaHandler) DeletePengurus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.DeletePengurus(c.Request.Context(), id)
	sess.FlashMessage = "Data pengurus berhasil dihapus!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
}

// ---------- Lapak ----------

func (h *MasterPenggunaHandler) LapakList(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	rows, _ := h.repo.ListLapak(c.Request.Context())
	korwils, _ := h.repo.ListKorwil(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":        "admin/lapak",
		"title":       "Manajemen Lapak",
		"lapak":       rows,
		"list_korwil": korwils,
		"can_mutate":  sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	})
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
	_ = h.repo.DeleteLapak(c.Request.Context(), id)
	sess.FlashMessage = "Data lapak berhasil dihapus!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/lapak")
}
