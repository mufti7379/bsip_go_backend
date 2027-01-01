package excel

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// ReadTableRows parses .xlsx or .csv uploads WITHOUT evaluating formulas (RawCellValue=true),
// mirroring CI4's calculateFormulas=false SSRF/formula-injection defense.
func ReadTableRows(filename string, data []byte) ([][]string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".csv":
		r := csv.NewReader(bytes.NewReader(data))
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("parse csv: %w", err)
		}
		return rows, nil
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("open xlsx: %w", err)
		}
		defer f.Close()
		sheet := f.GetSheetName(0)
		if sheet == "" {
			return nil, fmt.Errorf("workbook has no sheets")
		}
		return f.GetRows(sheet, excelize.Options{RawCellValue: true})
	default:
		return nil, fmt.Errorf("format file tidak didukung (gunakan .xlsx atau .csv)")
	}
}

// ParseExcelDate parses YYYY-MM-DD, d/m/Y, d-m-Y, short Excel date formats, or Excel serial numbers into YYYY-MM-DD.
func ParseExcelDate(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if serial, err := strconv.ParseFloat(raw, 64); err == nil && serial > 0 {
		if t, err := excelize.ExcelDateToTime(serial, false); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	// Trim ISO timestamp suffix if present (e.g. "2026-12-01T00:00:00Z" or "2026-12-01 00:00:00")
	if len(raw) >= 10 && (len(raw) == 10 || raw[10] == ' ' || raw[10] == 'T') {
		if t, err := time.Parse("2006-01-02", raw[:10]); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	for _, layout := range []string{
		"2006-01-02", "2006-1-2",
		"2006/01/02", "2006/1/2",
		"02/01/2006", "2/1/2006",
		"02-01-2006", "2-1-2006",
		"02/01/06", "2/1/06",
		"02-01-06", "2-1-06",
		"02-Jan-2006", "2-Jan-2006",
		"02-Jan-06", "2-Jan-06",
		"02 Jan 2006", "2 Jan 2006",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// ParseNumber parses standard or Indonesian-formatted numbers from Excel cells
// (e.g. "12.5", "12,5", "1.250,50", "5.000", "Rp 5.000", "12,5 kg").
func ParseNumber(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	// Strip common currency/unit decorations
	low := strings.ToLower(s)
	low = strings.TrimPrefix(low, "rp.")
	low = strings.TrimPrefix(low, "rp")
	low = strings.TrimSuffix(low, "kg")
	s = strings.TrimSpace(low)
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0
	}
	hasDot := strings.Contains(s, ".")
	hasComma := strings.Contains(s, ",")
	switch {
	case hasDot && hasComma:
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			// Indonesian: 1.250,50
			s = strings.ReplaceAll(s, ".", "")
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			// US: 1,250.50
			s = strings.ReplaceAll(s, ",", "")
		}
	case hasComma && !hasDot:
		// "12,5" -> "12.5", but "5,000" (3 digits after comma and no other comma) could be thousands or decimal
		if strings.Count(s, ",") > 1 {
			s = strings.ReplaceAll(s, ",", "")
		} else {
			s = strings.ReplaceAll(s, ",", ".")
		}
	case hasDot && !hasComma:
		// Multiple dots like "1.500.000" -> thousands separators
		if strings.Count(s, ".") > 1 {
			s = strings.ReplaceAll(s, ".", "")
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// ParseRupiah parses currency inputs where a single dot followed by 3 digits (e.g. "2.000", "15.000")
// is treated as an Indonesian thousands separator rather than a decimal point.
func ParseRupiah(raw string) float64 {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	low = strings.TrimPrefix(low, "rp.")
	low = strings.TrimPrefix(low, "rp")
	s = strings.ReplaceAll(strings.TrimSpace(low), " ", "")
	if strings.Count(s, ".") == 1 && !strings.Contains(s, ",") {
		parts := strings.SplitN(s, ".", 2)
		if len(parts[1]) == 3 && len(parts[0]) >= 1 && len(parts[0]) <= 3 {
			s = parts[0] + parts[1]
		}
	}
	return ParseNumber(s)
}

func Cell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func ReadAllLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxBytes))
}
