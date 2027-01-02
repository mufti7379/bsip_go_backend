package web

import (
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type PetaHandler struct {
	repo    repository.MasterRepository
	sessMgr *session.Manager
}

func NewPetaHandler(repo repository.MasterRepository, sessMgr *session.Manager) *PetaHandler {
	return &PetaHandler{repo: repo, sessMgr: sessMgr}
}

func (h *PetaHandler) Index(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	locations, _ := h.repo.ListBSUMapLocations(c.Request.Context())

	kecSet := make(map[string]struct{})
	kelMap := make(map[string][]string)
	for _, loc := range locations {
		if loc.NamaKecamatan != "" {
			kecSet[loc.NamaKecamatan] = struct{}{}
			if loc.NamaKelurahan != "" {
				kelMap[loc.NamaKecamatan] = append(kelMap[loc.NamaKecamatan], loc.NamaKelurahan)
			}
		}
	}
	kecList := make([]string, 0, len(kecSet))
	for k := range kecSet {
		kecList = append(kecList, k)
	}
	sort.Strings(kecList)

	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":           "admin/maps_view",
		"title":          "Peta Lokasi BSU",
		"locations":      locations,
		"list_kecamatan": kecList,
		"list_kelurahan": kelMap,
		"is_superadmin":  sess.RoleID == domain.RoleSuperAdmin,
	})
}

func (h *PetaHandler) StatusBSUJSON(c *gin.Context) {
	statuses, err := h.repo.ListBSUOnlineStatuses(c.Request.Context())
	if err != nil {
		statuses = []domain.BSUOnlineStatus{}
	}
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.JSON(http.StatusOK, statuses)
}

func (h *PetaHandler) SaveLocation(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	namaBSU := strings.TrimSpace(c.PostForm("nama_bsu"))
	if _, err := h.repo.InsertMapLocationBSU(
		c.Request.Context(),
		namaBSU,
		strings.TrimSpace(c.PostForm("nama_pic")),
		strings.TrimSpace(c.PostForm("alamat")),
		strings.TrimSpace(c.PostForm("latitude")),
		strings.TrimSpace(c.PostForm("longitude")),
	); err != nil {
		slog.Error("insert map location bsu failed", "nama_bsu", namaBSU, "error", err)
		sess.FlashError = "Gagal menyimpan lokasi BSU."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data BSU " + namaBSU + " berhasil ditandai!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}

func (h *PetaHandler) UpdateLocation(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.UpdateMapLocationBSU(
		c.Request.Context(),
		id,
		strings.TrimSpace(c.PostForm("nama_bsu")),
		strings.TrimSpace(c.PostForm("nama_pic")),
		strings.TrimSpace(c.PostForm("alamat")),
		strings.TrimSpace(c.PostForm("latitude")),
		strings.TrimSpace(c.PostForm("longitude")),
	); err != nil {
		slog.Error("update map location bsu failed", "id", id, "error", err)
		sess.FlashError = "Gagal memperbarui lokasi BSU."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data BSU berhasil diperbarui!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}

func (h *PetaHandler) DeleteLocation(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.DeleteBSU(c.Request.Context(), id); err != nil {
		slog.Error("delete map location bsu failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus lokasi BSU."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Lokasi BSU berhasil dihapus!"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}
