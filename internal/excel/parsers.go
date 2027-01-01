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

// ParseExcelDate parses YYYY-MM-DD, d/m/Y, d-m-Y, or Excel serial numbers into YYYY-MM-DD.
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
	for _, layout := range []string{
		"2006-01-02", "2006-1-2",
		"2006/01/02", "2006/1/2",
		"02/01/2006", "2/1/2006",
		"02-01-2006", "2-1-2006",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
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
