package repository

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
)

// UnmatchedProdukError is returned when none of the submitted waste item names
// match any row in m_produk, preventing silent 201 no-op saves.
type UnmatchedProdukError struct {
	Names []string
}

func (e *UnmatchedProdukError) Error() string {
	return fmt.Sprintf("unmatched m_produk names: %s", strings.Join(e.Names, ", "))
}

type HargaRepository interface {
	GetLatestPrices(ctx context.Context, bsuID int64, asOfDate string) (map[string]int, error)
	GetEffectivePricesWithFallback(ctx context.Context, bsuID int64, tglPenimbangan string) (map[string]int, error)
	UpsertTodayPrices(ctx context.Context, bsuID int64, today string, prices map[string]int) error
}

type MySQLHargaRepo struct {
	db *sql.DB
}

func NewMySQLHargaRepo(db *sql.DB) *MySQLHargaRepo {
	return &MySQLHargaRepo{db: db}
}

// flutterLegacyAliasPairs maps canonical Flutter constants.dart labels to legacy
// m_produk.nama_sampah values (from bsip_login_2026-07-19_150150.sql).
// Used bidirectionally so:
//   - POST /api/harga saves Flutter names even when m_produk still uses legacy names
//   - GET /api/harga also emits the exact Flutter key so installed APKs (exact match)
//     display the saved price instead of 0.
var flutterLegacyAliasPairs = [][2]string{
	{"Botol Bersih (PET A)", "Botol Bersih"},
	{"Botol Kotor (PET B)", "Botol Kotor"},
	{"Gelas Kotor (B)", "Gelas Kotor"},
	{"Plastik Kresek / Assoy", "Plastik Kresek"},
	{"Tutup Pet / Tutup Botol", "Tutup Pipet"},
	{"Injek / Mainan", "Injek/Mainan"},
	{"Naso / Jrigen", "Naso/Jrigen"},
	{"Hdpe", "HDPE"},
	{"Koran", "Kertas Koran"},
	{"Kardus", "Kardus Bekas"},
}

var (
	flutterToLegacyCompact = map[string]string{}
	legacyToFlutterExact   = map[string][]string{}
)

func init() {
	for _, pair := range flutterLegacyAliasPairs {
		fl, leg := pair[0], pair[1]
		flComp := NormalizeProdukCompact(fl)
		legComp := NormalizeProdukCompact(leg)
		flutterToLegacyCompact[flComp] = legComp
		legacyToFlutterExact[legComp] = append(legacyToFlutterExact[legComp], fl)
		// Also emit exact Flutter casing when DB casing differs (e.g., "HDPE" -> "Hdpe").
		if fl != leg {
			legacyToFlutterExact[flComp] = append(legacyToFlutterExact[flComp], fl)
		}
	}
}

func NormalizeProdukKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// NormalizeProdukCompact collapses whitespace and spaces around slashes so
// "Injek / Mainan" resolves to "injek/mainan".
func NormalizeProdukCompact(name string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(name)))
	s := strings.Join(fields, " ")
	s = strings.ReplaceAll(s, " / ", "/")
	s = strings.ReplaceAll(s, " /", "/")
	s = strings.ReplaceAll(s, "/ ", "/")
	return s
}

// ProdukLookupKeys returns candidate normalized lookup keys (exact norm, compact slash
// norm, and legacy m_produk alias if any) in priority order.
func ProdukLookupKeys(name string) []string {
	norm := NormalizeProdukKey(name)
	if norm == "" {
		return nil
	}
	comp := NormalizeProdukCompact(name)
	keys := []string{norm}
	if comp != norm {
		keys = append(keys, comp)
	}
	if legacy, ok := flutterToLegacyCompact[comp]; ok && legacy != comp {
		keys = append(keys, legacy)
	}
	return keys
}

func (r *MySQLHargaRepo) GetLatestPrices(ctx context.Context, bsuID int64, asOfDate string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(p.nama_sampah, ''), h.harga
		FROM m_harga h
		JOIN m_produk p ON p.id = h.id_produk
		INNER JOIN (
			SELECT id_produk,
			       COALESCE(
			           MAX(CASE WHEN berlaku_dari <= ? THEN berlaku_dari END),
			           MAX(berlaku_dari)
			       ) AS max_tgl
			FROM m_harga
			WHERE id_bsu = ?
			GROUP BY id_produk
		) latest ON h.id_produk = latest.id_produk
		         AND h.berlaku_dari = latest.max_tgl
		         AND h.id_bsu = ?
		ORDER BY h.id ASC`, asOfDate, bsuID, bsuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]int)
	for rows.Next() {
		var nama string
		var hargaVal sql.NullFloat64
		if err := rows.Scan(&nama, &hargaVal); err != nil {
			return nil, err
		}
		if strings.TrimSpace(nama) == "" {
			continue
		}
		harga := 0
		if hargaVal.Valid {
			harga = int(math.Round(hargaVal.Float64))
		}
		res[nama] = harga
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Emit Flutter alias keys for legacy m_produk names without overwriting any
	// direct DB row that already uses the Flutter label.
	snapshot := make(map[string]int, len(res))
	for k, v := range res {
		snapshot[k] = v
	}
	for nama, harga := range snapshot {
		if aliases, ok := legacyToFlutterExact[NormalizeProdukCompact(nama)]; ok {
			for _, alias := range aliases {
				if _, exists := res[alias]; !exists {
					res[alias] = harga
				}
			}
		}
	}
	return res, nil
}

// GetEffectivePricesWithFallback picks the latest price <= tglPenimbangan, falling back
// to the latest available price MAX(berlaku_dari) when tglPenimbangan precedes all stored
// effective dates (e.g. phone/server clock skew or backdated entry after initial price setup).
func (r *MySQLHargaRepo) GetEffectivePricesWithFallback(ctx context.Context, bsuID int64, tglPenimbangan string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(p.nama_sampah, ''), h.harga
		FROM m_harga h
		JOIN m_produk p ON p.id = h.id_produk
		INNER JOIN (
			SELECT id_produk,
			       COALESCE(
			           MAX(CASE WHEN berlaku_dari <= ? THEN berlaku_dari END),
			           MAX(berlaku_dari)
			       ) AS eff_tgl
			FROM m_harga
			WHERE id_bsu = ?
			GROUP BY id_produk
		) latest ON h.id_produk = latest.id_produk
		         AND h.berlaku_dari = latest.eff_tgl
		         AND h.id_bsu = ?
		ORDER BY h.id ASC`, tglPenimbangan, bsuID, bsuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]int)
	for rows.Next() {
		var nama string
		var hargaVal sql.NullFloat64
		if err := rows.Scan(&nama, &hargaVal); err != nil {
			return nil, err
		}
		if strings.TrimSpace(nama) == "" {
			continue
		}
		harga := 0
		if hargaVal.Valid {
			harga = int(math.Round(hargaVal.Float64))
		}
		res[nama] = harga
	}
	return res, rows.Err()
}

func (r *MySQLHargaRepo) UpsertTodayPrices(ctx context.Context, bsuID int64, today string, prices map[string]int) error {
	if len(prices) == 0 {
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Load all product names -> IDs in ONE query (eliminates N per-item SELECTs).
	// Use COALESCE because m_produk.nama_sampah is nullable in MySQL schema.
	prodRows, err := tx.QueryContext(ctx, `SELECT id, COALESCE(nama_sampah, '') FROM m_produk`)
	if err != nil {
		return err
	}
	prodByNorm := make(map[string]int64, 128)
	prodByCompact := make(map[string]int64, 128)
	for prodRows.Next() {
		var id int64
		var nama string
		if err := prodRows.Scan(&id, &nama); err != nil {
			prodRows.Close()
			return err
		}
		norm := NormalizeProdukKey(nama)
		if norm == "" {
			continue
		}
		prodByNorm[norm] = id
		prodByCompact[NormalizeProdukCompact(nama)] = id
	}
	if err := prodRows.Err(); err != nil {
		prodRows.Close()
		return err
	}
	prodRows.Close()

	// Map submitted product names -> canonical produkID -> price.
	priceByProd := make(map[int64]int, len(prices))
	var unmatched []string
	for namaSampah, harga := range prices {
		var pid int64
		var ok bool
		for _, k := range ProdukLookupKeys(namaSampah) {
			if id, found := prodByNorm[k]; found {
				pid, ok = id, true
				break
			}
			if id, found := prodByCompact[k]; found {
				pid, ok = id, true
				break
			}
		}
		if !ok {
			unmatched = append(unmatched, namaSampah)
			continue
		}
		priceByProd[pid] = harga
	}
	if len(unmatched) > 0 {
		sort.Strings(unmatched)
		slog.Warn("api harga upsert unmatched products", "bsu_id", bsuID, "unmatched_count", len(unmatched), "unmatched", unmatched)
	}
	if len(priceByProd) == 0 {
		return &UnmatchedProdukError{Names: unmatched}
	}

	// 2. Load existing today & future rows for this BSU in ONE query.
	existRows, err := tx.QueryContext(ctx,
		`SELECT id_produk, DATE_FORMAT(berlaku_dari, '%Y-%m-%d') FROM m_harga WHERE id_bsu = ? AND berlaku_dari >= ?`,
		bsuID, today)
	if err != nil {
		return err
	}
	hasToday := make(map[int64]bool, len(priceByProd))
	hasTodayOrFuture := make(map[int64]bool, len(priceByProd))
	for existRows.Next() {
		var pid int64
		var tgl string
		if err := existRows.Scan(&pid, &tgl); err != nil {
			existRows.Close()
			return err
		}
		if _, wanted := priceByProd[pid]; !wanted {
			continue
		}
		hasTodayOrFuture[pid] = true
		if tgl == today {
			hasToday[pid] = true
		}
	}
	if err := existRows.Err(); err != nil {
		existRows.Close()
		return err
	}
	existRows.Close()

	// Deterministic product ID order for clean SQL & tests.
	prodIDs := make([]int64, 0, len(priceByProd))
	for pid := range priceByProd {
		prodIDs = append(prodIDs, pid)
	}
	sort.Slice(prodIDs, func(i, j int) bool { return prodIDs[i] < prodIDs[j] })

	// 3. Batch-UPDATE all existing today and stale future-dated rows in ONE query.
	var updIDs []int64
	for _, pid := range prodIDs {
		if hasTodayOrFuture[pid] {
			updIDs = append(updIDs, pid)
		}
	}
	if len(updIDs) > 0 {
		var caseParts strings.Builder
		var inPh []string
		args := make([]any, 0, len(updIDs)*3+2)
		for _, pid := range updIDs {
			caseParts.WriteString(" WHEN ? THEN ?")
			args = append(args, pid, priceByProd[pid])
		}
		args = append(args, bsuID, today)
		for _, pid := range updIDs {
			inPh = append(inPh, "?")
			args = append(args, pid)
		}
		query := "UPDATE m_harga SET harga = CASE id_produk" + caseParts.String() +
			" END WHERE id_bsu = ? AND berlaku_dari >= ? AND id_produk IN (" +
			strings.Join(inPh, ",") + ")"
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}

	// 4. Batch-INSERT all products missing a row for today in ONE multi-row INSERT.
	// Omit created_at so MySQL DEFAULT CURRENT_TIMESTAMP populates it (mirrors CI4 Harga.php).
	var insIDs []int64
	for _, pid := range prodIDs {
		if !hasToday[pid] {
			insIDs = append(insIDs, pid)
		}
	}
	if len(insIDs) > 0 {
		valPh := make([]string, 0, len(insIDs))
		args := make([]any, 0, len(insIDs)*4)
		for _, pid := range insIDs {
			valPh = append(valPh, "(?, ?, ?, ?)")
			args = append(args, bsuID, pid, priceByProd[pid], today)
		}
		query := "INSERT INTO m_harga (id_bsu, id_produk, harga, berlaku_dari) VALUES " +
			strings.Join(valPh, ",")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}

	return tx.Commit()
}
