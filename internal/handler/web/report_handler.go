package web

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/pdf"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

var reportISODateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type ReportHandler struct {
	repo repository.ReportRepository
}

func NewReportHandler(repo repository.ReportRepository) *ReportHandler {
	return &ReportHandler{repo: repo}
}

func parseDateParam(raw string) string {
	raw = strings.TrimSpace(raw)
	if reportISODateRe.MatchString(raw) {
		return raw
	}
	return ""
}

func parseDTFilter(c *gin.Context, defaultCurrentMonth bool) (int, repository.ReportFilter) {
	draw, _ := strconv.Atoi(c.DefaultQuery("draw", "1"))
	start, _ := strconv.Atoi(c.DefaultQuery("start", "0"))
	length := 25
	if raw := c.Query("length"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v != 0 {
			length = v
		}
	}

	minDate := parseDateParam(c.Query("min_date"))
	maxDate := parseDateParam(c.Query("max_date"))
	if defaultCurrentMonth && minDate == "" {
		minDate = time.Now().Format("2006-01-01")
	}

	return draw, repository.ReportFilter{
		MinDate:   minDate,
		MaxDate:   maxDate,
		IDBSU:     strings.TrimSpace(c.Query("id_bsu")),
		IDLapak:   strings.TrimSpace(c.Query("id_lapak")),
		Kecamatan: strings.TrimSpace(c.Query("kecamatan")),
		Kelurahan: strings.TrimSpace(c.Query("kelurahan")),
		RW:        strings.TrimSpace(c.Query("rw")),
		Status:    strings.TrimSpace(c.Query("status")),
		Search:    strings.TrimSpace(c.Query("search[value]")),
		OrderDir:  c.DefaultQuery("order[0][dir]", "desc"),
		Start:     start,
		Length:    length,
	}
}

// ---------- SSR View Endpoints ----------

func (h *ReportHandler) TotalPenyetoranView(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":            "admin/totalpenyetoran",
		"title":           "Total Penyetoran",
		"is_superadmin":   sess.RoleID == domain.RoleSuperAdmin,
		"is_admin":        sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
		"can_import":      sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
		"can_see_finance": sess.RoleID != domain.RoleUser,
	})
}

func (h *ReportHandler) JenisSampahView(c *gin.Context) {
	sd := parseDateParam(c.Query("start_date"))
	ed := parseDateParam(c.Query("end_date"))
	rows, err := h.repo.ListJenisSampahRekap(c.Request.Context(), sd, ed)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat rekap jenis sampah."})
		return
	}
	var totalKg float64
	for _, r := range rows {
		totalKg += r.TotalBerat
	}
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":         "admin/jenis_sampah",
		"title":        "Rekap Kategori & Jenis Sampah",
		"list_sampah":  rows,
		"start_date":   sd,
		"end_date":     ed,
		"total_berat":  totalKg,
		"total_produk": len(rows),
	})
}

// ExportPDFRekapSampah renders synchronous portrait PDF for GET /dashboard/laporan/export_pdf_rekap_sampah.
func (h *ReportHandler) ExportPDFRekapSampah(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	canSeeFinance := sess == nil || sess.RoleID != domain.RoleUser
	sd := parseDateParam(c.Query("start_date"))
	ed := parseDateParam(c.Query("end_date"))
	rows, err := h.repo.ListJenisSampahRekap(c.Request.Context(), sd, ed)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat data PDF."})
		return
	}
	built, err := pdf.RenderJenisSampahPDFWithFinance(rows, sd, ed, canSeeFinance)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal merender PDF."})
		return
	}
	disp := "inline"
	if c.Query("download") == "1" {
		disp = "attachment"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, built.Filename))
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, "application/pdf", built.Bytes)
}

func (h *ReportHandler) RekapLapakView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_lapak", "title": "Rekap Nilai Lapak ke BSU"})
}
func (h *ReportHandler) RekapBSUView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_bsu", "title": "Rekap BSU"})
}
func (h *ReportHandler) RekapBSUBulananView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_bsu_bulanan", "title": "Rekap Total BSU Per Bulan"})
}
func (h *ReportHandler) RekapItemSampahView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_item_sampah_bsu", "title": "Rekap Item Sampah BSU Per Bulan"})
}
func (h *ReportHandler) RekapRWView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_rw", "title": "Rekap RW"})
}
func (h *ReportHandler) RekapKecamatanView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/rekap_kecamatan", "title": "Rekap Kecamatan"})
}

// ---------- Server-Side DataTables JSON Endpoints ----------

func (h *ReportHandler) TotalPenyetoranData(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	canSeeFinance := sess.RoleID != domain.RoleUser
	draw, f := parseDTFilter(c, false)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "3"))
	colMap := map[int]string{
		1: "nama_bsu", 2: "nama_lapak", 3: "tgl_penimbangan",
		4: "nama_kelurahan", 5: "koordinator", 6: "total_berat_all",
	}
	if canSeeFinance {
		colMap[7] = "total_tabungan_all"
		colMap[8] = "nasabah_setor"
	} else {
		colMap[7] = "nasabah_setor"
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "penyetoran", draw, f, canSeeFinance)
}

func (h *ReportHandler) RekapLapakData(c *gin.Context) {
	draw, f := parseDTFilter(c, true)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "1"))
	colMap := map[int]string{
		1: "tahun_bulan", 2: "nama_lapak", 3: "kecamatan_lapak",
		4: "nama_bsu", 5: "kecamatan_bsu", 6: "jumlah_setor", 7: "total_berat", 8: "total_nilai",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_lapak", draw, f, true)
}

func (h *ReportHandler) RekapBSUData(c *gin.Context) {
	draw, f := parseDTFilter(c, false)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "1"))
	colMap := map[int]string{
		1: "nama_bsu", 2: "alamat", 3: "nama_rw", 4: "nama_kelurahan",
		5: "nama_kecamatan", 6: "is_active", 7: "jumlah_sesi", 8: "total_kg",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_bsu_list", draw, f, true)
}

func (h *ReportHandler) RekapBSUBulananData(c *gin.Context) {
	draw, f := parseDTFilter(c, false)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "2"))
	colMap := map[int]string{
		2: "tahun_bulan", 3: "nama_bsu", 4: "pic_bsu", 5: "nama_kelurahan",
		6: "nama_rw", 7: "jumlah_setor", 8: "total_berat", 9: "total_tabungan", 10: "total_nasabah_setor",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_bsu", draw, f, true)
}

func (h *ReportHandler) RekapItemSampahData(c *gin.Context) {
	draw, f := parseDTFilter(c, false)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "1"))
	colMap := map[int]string{
		1: "tahun_bulan", 2: "nama_bsu", 3: "nama_kelurahan", 4: "nama_rw",
		5: "jenis_sampah", 6: "tipe_sampah", 7: "nama_sampah", 8: "total_berat", 9: "total_nilai",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_item_sampah", draw, f, true)
}

func (h *ReportHandler) RekapRWData(c *gin.Context) {
	draw, f := parseDTFilter(c, true)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "1"))
	colMap := map[int]string{
		1: "tgl_penimbangan", 2: "kecamatan", 3: "kelurahan", 4: "nama_rw",
		5: "nama_bsu", 6: "nama_lapak", 7: "total_berat", 8: "total_nilai",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_rw", draw, f, true)
}

func (h *ReportHandler) RekapKecamatanData(c *gin.Context) {
	draw, f := parseDTFilter(c, true)
	colIdx, _ := strconv.Atoi(c.DefaultQuery("order[0][column]", "0"))
	colMap := map[int]string{
		0: "kecamatan", 1: "jumlah_bsu", 2: "jumlah_rw", 3: "jumlah_setor", 4: "total_berat", 5: "total_nilai",
	}
	f.OrderCol = colMap[colIdx]
	h.serveDataTable(c, "rekap_kecamatan", draw, f, true)
}

func (h *ReportHandler) serveDataTable(c *gin.Context, reportType string, draw int, f repository.ReportFilter, canSeeFinance bool) {
	total, filtered, data, summary, err := h.repo.QueryDataTablePage(c.Request.Context(), reportType, f, canSeeFinance)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat data laporan."})
		return
	}
	if data == nil {
		data = []map[string]any{}
	}
	resp := gin.H{
		"draw":            draw,
		"recordsTotal":    total,
		"recordsFiltered": filtered,
		"data":            data,
	}
	if summary != nil {
		resp["summary"] = summary
	}
	c.JSON(http.StatusOK, resp)
}
