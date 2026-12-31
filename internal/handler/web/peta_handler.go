package web

import (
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
	_, _ = h.repo.InsertMapLocationBSU(
		c.Request.Context(),
		namaBSU,
		strings.TrimSpace(c.PostForm("nama_pic")),
		strings.TrimSpace(c.PostForm("alamat")),
		strings.TrimSpace(c.PostForm("latitude")),
		strings.TrimSpace(c.PostForm("longitude")),
	)
	sess.FlashMessage = "Data BSU " + namaBSU + " berhasil ditandai!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}

func (h *PetaHandler) UpdateLocation(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.UpdateMapLocationBSU(
		c.Request.Context(),
		id,
		strings.TrimSpace(c.PostForm("nama_bsu")),
		strings.TrimSpace(c.PostForm("nama_pic")),
		strings.TrimSpace(c.PostForm("alamat")),
		strings.TrimSpace(c.PostForm("latitude")),
		strings.TrimSpace(c.PostForm("longitude")),
	)
	sess.FlashMessage = "Data BSU berhasil diperbarui!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}

func (h *PetaHandler) DeleteLocation(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.DeleteBSU(c.Request.Context(), id)
	sess.FlashMessage = "Lokasi BSU berhasil dihapus!"
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/peta")
}
