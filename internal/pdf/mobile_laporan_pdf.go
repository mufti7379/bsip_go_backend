package pdf

import (
	"math"
	"sort"

	"bsip-backend/internal/domain"
)

// RenderMobileLaporanPDF builds the A4 portrait PDF receipt for GET /api/laporan/:id/pdf
// using the unified official BSIP Bukti Penyetoran PDF format.
func RenderMobileLaporanPDF(header *domain.PenimbanganHeader, detail *domain.MobileLaporanDetail) ([]byte, error) {
	items := make([]domain.PenimbanganDetailItem, 0)

	if detail != nil {
		orgKeys := make([]string, 0, len(detail.Organik))
		for k := range detail.Organik {
			orgKeys = append(orgKeys, k)
		}
		sort.Strings(orgKeys)
		for _, k := range orgKeys {
			e := detail.Organik[k]
			items = append(items, domain.PenimbanganDetailItem{
				NamaSampah:    k,
				JenisSampah:   "Organik",
				TipeSampah:    "Organik",
				Berat:         e.Berat,
				HargaSaatIni:  int(math.Round(e.Harga)),
				SubtotalHarga: e.Berat * e.Harga,
			})
		}

		anorgCats := make([]string, 0, len(detail.Anorganik))
		for c := range detail.Anorganik {
			anorgCats = append(anorgCats, c)
		}
		sort.Strings(anorgCats)
		for _, cat := range anorgCats {
			catItems := detail.Anorganik[cat]
			names := make([]string, 0, len(catItems))
			for n := range catItems {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				e := catItems[n]
				items = append(items, domain.PenimbanganDetailItem{
					NamaSampah:    n,
					JenisSampah:   "Anorganik",
					TipeSampah:    cat,
					Berat:         e.Berat,
					HargaSaatIni:  int(math.Round(e.Harga)),
					SubtotalHarga: e.Berat * e.Harga,
				})
			}
		}
	}

	built, err := RenderBuktiPenyetoranPDF(header, items, true, nil)
	if err != nil {
		return nil, err
	}
	return built.Bytes, nil
}
