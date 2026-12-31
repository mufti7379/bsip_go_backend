package web

import (
	"fmt"
	"net/http"

	"bsip-backend/internal/excel"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"

	"github.com/gin-gonic/gin"
)

const maxExcelUploadBytes = 25 * 1024 * 1024

type ImportHandler struct {
	svc     *service.ImportService
	master  repository.MasterRepository
	laporan repository.LaporanRepository
	rbac    repository.RBACRepository
	sessMgr *session.Manager
}

func NewImportHandler(
	svc *service.ImportService,
	master repository.MasterRepository,
	laporan repository.LaporanRepository,
	rbac repository.RBACRepository,
	sessMgr *session.Manager,
) *ImportHandler {
	return &ImportHandler{svc: svc, master: master, laporan: laporan, rbac: rbac, sessMgr: sessMgr}
}

func streamXLSX(c *gin.Context, filename string, data []byte, err error) {
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat template Excel."})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Header("Cache-Control", "max-age=0")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

func readUploadedExcel(c *gin.Context) (string, []byte, error) {
	fh, err := c.FormFile("file_excel")
	if err != nil || fh == nil {
		return "", nil, fmt.Errorf("file_excel tidak ditemukan")
	}
	f, err := fh.Open()
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	data, err := excel.ReadAllLimited(f, maxExcelUploadBytes)
	return fh.Filename, data, err
}

// ---------- Templates ----------

func (h *ImportHandler) TemplateBSU(c *gin.Context) {
	ctx := c.Request.Context()
	korwils, _ := h.master.ListKorwil(ctx)
	kecList := make([]string, 0, len(korwils))
	kelByKec := make(map[string][]string, len(korwils))
	for _, k := range korwils {
		kecList = append(kecList, k.NamaKecamatan)
		kels, _ := h.master.ListKelurahanByKecamatan(ctx, k.NamaKecamatan)
		kelByKec[k.NamaKecamatan] = kels
	}
	b, err := excel.BuildTemplateBSU(kecList, kelByKec)
	streamXLSX(c, "template_import_bsu.xlsx", b, err)
}

func (h *ImportHandler) TemplateKoorlap(c *gin.Context) {
	b, err := excel.BuildTemplateKoorlap()
	streamXLSX(c, "template_import_koorlap.xlsx", b, err)
}

func (h *ImportHandler) TemplatePengurus(c *gin.Context) {
	b, err := excel.BuildTemplatePengurus()
	streamXLSX(c, "template_import_pengurus.xlsx", b, err)
}

func (h *ImportHandler) TemplateLapak(c *gin.Context) {
	korwils, _ := h.master.ListKorwil(c.Request.Context())
	kecList := make([]string, 0, len(korwils))
	for _, k := range korwils {
		kecList = append(kecList, k.NamaKecamatan)
	}
	b, err := excel.BuildTemplateLapak(kecList)
	streamXLSX(c, "template_import_lapak.xlsx", b, err)
}

func (h *ImportHandler) TemplateUser(c *gin.Context) {
	roles, _ := h.rbac.ListRoles(c.Request.Context())
	b, err := excel.BuildTemplateUser(roles)
	streamXLSX(c, "template_import_user.xlsx", b, err)
}

func (h *ImportHandler) TemplatePenyetoran(c *gin.Context) {
	ctx := c.Request.Context()
	korwils, _ := h.master.ListKorwil(ctx)
	kecList := make([]string, 0, len(korwils))
	kelByKec := make(map[string][]string, len(korwils))
	for _, k := range korwils {
		kecList = append(kecList, k.NamaKecamatan)
		kels, _ := h.master.ListKelurahanByKecamatan(ctx, k.NamaKecamatan)
		kelByKec[k.NamaKecamatan] = kels
	}
	lapaks, _ := h.master.ListLapak(ctx)
	bsus, _ := h.master.ListBSUWithPenimbangan(ctx)
	produks, _ := h.laporan.ListAllProduk(ctx)

	b, err := excel.BuildTemplatePenyetoran(excel.PenyetoranTemplateData{
		KecamatanList:  kecList,
		KelurahanByKec: kelByKec,
		LapakList:      lapaks,
		BSUList:        bsus,
		ProdukList:     produks,
	})
	streamXLSX(c, "template_import_penyetoran_detail.xlsx", b, err)
}

// ---------- Imports ----------

func (h *ImportHandler) ImportBSU(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/bsu")
		return
	}
	res, err := h.svc.ImportBSU(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d data BSU berhasil diimport. %d baris gagal.", res.SuccessCount, len(res.Errors))
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/bsu")
}

func (h *ImportHandler) ImportKoorlap(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/pengguna/koorlap")
		return
	}
	res, err := h.svc.ImportKoorlap(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d data Koordinator Lapangan berhasil diimport.", res.SuccessCount)
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/koorlap")
}

func (h *ImportHandler) ImportPengurus(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
		return
	}
	res, err := h.svc.ImportPengurus(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d data Pengurus berhasil diimport.", res.SuccessCount)
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/pengurus")
}

func (h *ImportHandler) ImportLapak(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/pengguna/lapak")
		return
	}
	res, err := h.svc.ImportLapak(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d data Lapak berhasil diimport.", res.SuccessCount)
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/pengguna/lapak")
}

func (h *ImportHandler) ImportUser(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/system/users")
		return
	}
	res, err := h.svc.ImportUser(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d user berhasil diimport.", res.SuccessCount)
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/system/users")
}

func (h *ImportHandler) ImportPenyetoran(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		sess.FlashError = "File tidak valid! Gunakan format .xlsx atau .csv."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/dashboard/laporan/totalpenyetoran")
		return
	}
	res, err := h.svc.ImportPenyetoranDirect(c.Request.Context(), name, data)
	if err != nil {
		sess.FlashError = err.Error()
	} else {
		sess.FlashMessage = fmt.Sprintf("%d event penyetoran (%d item detail) berhasil diimport.", res.SuccessCount, res.DetailCount)
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/dashboard/laporan/totalpenyetoran")
}

func (h *ImportHandler) PreviewPenyetoran(c *gin.Context) {
	sid, _ := middleware.GetWebSession(c)
	name, data, err := readUploadedExcel(c)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "File tidak valid! Gunakan format .xlsx atau .csv."})
		return
	}
	res, err := h.svc.PreviewPenyetoran(c.Request.Context(), sid, name, data)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"events": res.Events,
		"gagal":  res.Gagal,
	})
}

func (h *ImportHandler) ConfirmPenyetoran(c *gin.Context) {
	sid, _ := middleware.GetWebSession(c)
	res, found, err := h.svc.ConfirmPenyetoran(c.Request.Context(), sid)
	if err != nil || !found {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Data preview tidak ditemukan. Silakan upload ulang file Excel."})
		return
	}
	status := "error"
	if res.SuccessCount > 0 {
		status = "success"
	}
	msg := fmt.Sprintf("%d event penyetoran (%d item detail) berhasil diimport.", res.SuccessCount, res.DetailCount)
	c.JSON(http.StatusOK, gin.H{
		"status":  status,
		"message": msg,
		"sukses":  res.SuccessCount,
		"detail":  res.DetailCount,
		"gagal":   res.Errors,
	})
}
