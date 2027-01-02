package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type BSUHandler struct {
	svc     *service.MasterService
	repo    repository.MasterRepository
	sessMgr *session.Manager
}

func NewBSUHandler(svc *service.MasterService, repo repository.MasterRepository, sessMgr *session.Manager) *BSUHandler {
	return &BSUHandler{svc: svc, repo: repo, sessMgr: sessMgr}
}

func (h *BSUHandler) Index(c *gin.Context) {
	bsuData, _ := h.repo.ListBSUWithPenimbangan(c.Request.Context())
	korwils, _ := h.repo.ListKorwil(c.Request.Context())
	kecList := make([]string, 0, len(korwils))
	for _, k := range korwils {
		kecList = append(kecList, k.NamaKecamatan)
	}
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":          "admin/masterbsu",
		"title":         "Master Bank Sampah Unit",
		"bsu":           bsuData,
		"kecamatanList": kecList,
	})
}

func (h *BSUHandler) Get(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetBSUDetail(c.Request.Context(), id)
	c.JSON(http.StatusOK, row)
}

func (h *BSUHandler) GetKelurahan(c *gin.Context) {
	rows, _ := h.repo.ListKelurahanByKecamatan(c.Request.Context(), c.Query("kecamatan"))
	c.JSON(http.StatusOK, rows)
}

func (h *BSUHandler) GetKorlap(c *gin.Context) {
	rows, _ := h.repo.ListKorlapByWilayah(c.Request.Context(), c.Query("kecamatan"), c.Query("kelurahan"))
	c.JSON(http.StatusOK, rows)
}

// WilayahFilterAPI serves live cascading filter options (kecamatan, kelurahan, rw, bsu, lapak)
// directly from MySQL for all report & master filter bars.
func (h *BSUHandler) WilayahFilterAPI(c *gin.Context) {
	kec := strings.TrimSpace(c.Query("kecamatan"))
	kel := strings.TrimSpace(c.Query("kelurahan"))
	rw := strings.TrimSpace(c.Query("rw"))

	if q, ok := h.repo.(repository.WilayahFilterQuerier); ok {
		opts, err := q.QueryWilayahFilterOptions(c.Request.Context(), kec, kel, rw)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat data filter wilayah."})
			return
		}
		c.JSON(http.StatusOK, opts)
		return
	}

	// Fallback for non-SQL mock repositories in unit tests
	bsus, _ := h.repo.ListBSUWithPenimbangan(c.Request.Context())
	lapaks, _ := h.repo.ListLapak(c.Request.Context())
	kecSet, kelSet, rwSet := map[string]bool{}, map[string]bool{}, map[string]bool{}
	opts := &repository.WilayahFilterOptions{
		Kecamatan: []string{}, Kelurahan: []string{}, RW: []string{},
		BSU: []repository.WilayahBSUOption{}, Lapak: []repository.WilayahLapakOption{},
	}
	for _, b := range bsus {
		if b.NamaKecamatan != "" {
			kecSet[b.NamaKecamatan] = true
		}
		if kec != "" && !strings.EqualFold(b.NamaKecamatan, kec) {
			continue
		}
		if b.NamaKelurahan != "" {
			kelSet[b.NamaKelurahan] = true
		}
		if kel != "" && !strings.EqualFold(b.NamaKelurahan, kel) {
			continue
		}
		if b.NamaRW != "" {
			rwSet[b.NamaRW] = true
		}
		if rw != "" && !strings.EqualFold(b.NamaRW, rw) {
			continue
		}
		opts.BSU = append(opts.BSU, repository.WilayahBSUOption{ID: b.ID, NamaBSU: b.NamaBSU})
	}
	for k := range kecSet {
		opts.Kecamatan = append(opts.Kecamatan, k)
	}
	for k := range kelSet {
		opts.Kelurahan = append(opts.Kelurahan, k)
	}
	for k := range rwSet {
		opts.RW = append(opts.RW, k)
	}
	sort.Strings(opts.Kecamatan)
	sort.Strings(opts.Kelurahan)
	sort.Strings(opts.RW)
	for _, l := range lapaks {
		if kec == "" || strings.EqualFold(l.Domisili, kec) {
			opts.Lapak = append(opts.Lapak, repository.WilayahLapakOption{ID: l.ID, NamaLapak: l.NamaLapak, Domisili: l.Domisili})
		}
	}
	c.JSON(http.StatusOK, opts)
}

func (h *BSUHandler) Save(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	nasabah, _ := strconv.Atoi(c.PostForm("jumlah_nasabah"))
	idKorlap, _ := strconv.ParseInt(c.PostForm("id_korlap"), 10, 64)
	hariBuka := c.PostFormArray("hari_buka")
	if len(hariBuka) == 0 {
		hariBuka = c.PostFormArray("hari_buka[]")
	}

	msg, err := h.svc.SaveBSU(c.Request.Context(), service.SaveBSUInput{
		ID:              id,
		NamaBSU:         c.PostForm("nama_bsu"),
		SK:              c.PostForm("sk"),
		EmailBSU:        c.PostForm("email_bsu"),
		NamaPIC:         c.PostForm("nama_pic"),
		Alamat:          c.PostForm("alamat"),
		JumlahNasabah:   nasabah,
		HariBuka:        hariBuka,
		JamBuka:         c.PostForm("jam_buka"),
		JamTutup:        c.PostForm("jam_tutup"),
		Latitude:        c.PostForm("latitude"),
		Longitude:       c.PostForm("longitude"),
		IDKorlap:        idKorlap,
		NamaRW:          c.PostForm("nama_rw"),
		Password:        c.PostForm("password"),
		ConfirmPassword: c.PostForm("confirm_password"),
	})
	if err != nil {
		sess.FlashError = msg
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = msg
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Activate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.SetBSUActive(c.Request.Context(), id, 1, false); err != nil {
		slog.Error("activate bsu failed", "id", id, "error", err)
		sess.FlashError = "Gagal mengaktifkan BSU."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "BSU berhasil diaktifkan kembali."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Deactivate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.SetBSUActive(c.Request.Context(), id, 0, true); err != nil {
		slog.Error("deactivate bsu failed", "id", id, "error", err)
		sess.FlashError = "Gagal menonaktifkan BSU."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "BSU berhasil dinonaktifkan."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

// BulkStatus handles POST /manage/bsu/bulk-status to activate or deactivate multiple BSUs at once.
func (h *BSUHandler) BulkStatus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	isAJAX := strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest")

	action := strings.ToLower(strings.TrimSpace(c.PostForm("action")))
	var active int
	var clearSession bool
	var successVerb string
	switch action {
	case "activate":
		active = 1
		clearSession = false
		successVerb = "diaktifkan kembali"
	case "deactivate":
		active = 0
		clearSession = true
		successVerb = "dinonaktifkan"
	default:
		msg := "Aksi status BSU tidak valid."
		if isAJAX {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"status": "error", "message": msg})
			return
		}
		sess.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/bsu")
		return
	}

	rawVals := append([]string{}, c.PostFormArray("ids[]")...)
	rawVals = append(rawVals, c.PostFormArray("ids")...)
	seen := make(map[int64]struct{}, len(rawVals))
	ids := make([]int64, 0, len(rawVals))
	for _, raw := range rawVals {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || id <= 0 {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}

	if len(ids) == 0 {
		msg := "Pilih minimal satu BSU terlebih dahulu."
		if isAJAX {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"status": "error", "message": msg})
			return
		}
		sess.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/bsu")
		return
	}

	var err error
	if bulkRepo, ok := h.repo.(repository.BSUBulkStatusUpdater); ok {
		_, err = bulkRepo.SetBSUActiveBulk(c.Request.Context(), ids, active, clearSession)
	} else {
		for _, id := range ids {
			if e := h.repo.SetBSUActive(c.Request.Context(), id, active, clearSession); e != nil {
				err = e
				break
			}
		}
	}
	if err != nil {
		msg := "Gagal memperbarui status BSU terpilih."
		if isAJAX {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": msg})
			return
		}
		sess.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/bsu")
		return
	}

	msg := fmt.Sprintf("%d BSU berhasil %s.", len(ids), successVerb)
	if isAJAX {
		c.JSON(http.StatusOK, gin.H{"status": "success", "count": len(ids), "message": msg})
		return
	}
	sess.FlashMessage = msg
	sess.FlashError = ""
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Delete(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.DeleteBSU(c.Request.Context(), id); err != nil {
		slog.Error("delete bsu failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus data BSU (pastikan tidak ada data transaksi terkait)."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Data BSU berhasil dihapus permanen."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

// VerifyActivation handles GET /auth/verify/:token (restores missing CI4 route).
func (h *BSUHandler) VerifyActivation(c *gin.Context) {
	sid, sess := h.sessMgr.Load(c)
	token := c.Param("token")
	ok, err := h.svc.ActivateByEmailToken(c.Request.Context(), token)
	if err == nil && ok {
		sess.FlashMessage = "Akun berhasil diaktifkan! Silakan login."
	} else {
		sess.FlashError = "Token tidak valid."
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/login")
}
