package web

import (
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
	} else {
		sess.FlashMessage = msg
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Activate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.SetBSUActive(c.Request.Context(), id, 1, false)
	sess.FlashMessage = "BSU berhasil diaktifkan kembali."
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Deactivate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.SetBSUActive(c.Request.Context(), id, 0, true)
	sess.FlashMessage = "BSU berhasil dinonaktifkan."
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *BSUHandler) Delete(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.DeleteBSU(c.Request.Context(), id)
	sess.FlashMessage = "Data BSU berhasil dihapus permanen."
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
