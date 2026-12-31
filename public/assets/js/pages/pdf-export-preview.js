// Alur export PDF 2 tombol: tombol PERTAMA (yang sudah ada di toolbar) cuma
// hitung jumlah baris lewat endpoint DataTables yang sudah ada (cepat, cuma
// count + 1 baris, bukan render PDF) dan tampilkan ringkasannya di halaman.
// Ringkasan itu memunculkan tombol KEDUA ("Preview & Export PDF") -- tombol
// itu cuma bikin job (queueExportPdf, cepat) lalu polling status. Render PDF
// sungguhan dikerjakan ProcessPdfExportQueue.php di worker terpisah (lihat
// komentar di sana) supaya Dompdf yang berat tidak menahan PHP-FPM.
(function () {
    // Harus sama dengan Admin::MAX_EXPORT_ROWS di backend -- dicek di sini juga
    // supaya user lihat peringatan yang jelas SEBELUM klik generate, bukan nunggu
    // response error dari server.
    const MAX_EXPORT_ROWS = 2000;
    const POLL_INTERVAL_MS = 1500;
    const MAX_POLL_ATTEMPTS = 120; // ~3 menit -- lebih dari cukup utk 2000 baris @768M

    function fmtDate(d) {
        if (!d) return '-';
        let parts = d.split('-');
        return parts.length === 3 ? (parts[2] + '-' + parts[1] + '-' + parts[0]) : d;
    }

    function resetModalSize() {
        $('#modalPdfExportPreview .modal-dialog')
            .removeClass('modal-xl modal-dialog-scrollable')
            .addClass('modal-lg modal-dialog-centered');
    }

    $(document).on('hidden.bs.modal', '#modalPdfExportPreview', resetModalSize);

    function showModalError(message) {
        let $body   = $('#pdfExportModalBody');
        let $footer = $('#pdfExportModalFooter');
        $body.html('<div class="alert alert-danger mb-0"><i class="ri-error-warning-line me-1"></i> ' + message + '</div>');
        $footer.html('<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Tutup</button>');
    }

    function showPdfReady(config, jobId) {
        resetModalSize();
        let $body = $('#pdfExportModalBody');
        let $footer = $('#pdfExportModalFooter');
        let url = config.downloadUrl + '/' + jobId;

        $('#modalPdfExportPreview .modal-dialog')
            .removeClass('modal-lg modal-dialog-centered')
            .addClass('modal-xl modal-dialog-scrollable');
        $body.html('<iframe src="' + url + '" style="width:100%; height:75vh; border:0;"></iframe>');
        $footer.html(
            '<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Tutup</button>' +
            '<a href="' + url + '" target="_blank" class="btn btn-danger"><i class="ri-download-line me-1"></i> Unduh PDF</a>'
        );
    }

    function pollStatus(config, jobId, attempt) {
        attempt = attempt || 0;

        $.get(config.statusUrl + '/' + jobId)
            .done(function (json) {
                if (json.status === 'done') {
                    showPdfReady(config, jobId);
                    return;
                }
                if (json.status === 'failed') {
                    showModalError('Gagal membuat PDF. ' + (json.error_message ? '<br><small class="text-muted">' + $('<div>').text(json.error_message).html() + '</small>' : 'Server mungkin sedang sibuk, coba lagi.'));
                    return;
                }
                if (attempt >= MAX_POLL_ATTEMPTS) {
                    showModalError('Export PDF masih diproses tapi sudah terlalu lama ditunggu. Coba buka lagi beberapa saat lagi.');
                    return;
                }
                setTimeout(function () { pollStatus(config, jobId, attempt + 1); }, POLL_INTERVAL_MS);
            })
            .fail(function () {
                showModalError('Gagal memeriksa status export. Server mungkin sedang sibuk, coba lagi.');
            });
    }

    // Tombol KEDUA: bikin job export (cepat) lalu polling sampai selesai, baru preview.
    function generatePdf(config) {
        resetModalSize();
        let $body   = $('#pdfExportModalBody');
        let $footer = $('#pdfExportModalFooter');
        let modal   = bootstrap.Modal.getOrCreateInstance(document.getElementById('modalPdfExportPreview'));

        $body.html('<div class="text-center py-4"><div class="spinner-border text-danger" role="status"></div><p class="mt-2 mb-0 text-muted">Membuat PDF, mohon tunggu...</p></div>');
        $footer.html('<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Batal</button>');
        modal.show();

        let postData = $.extend({}, config.filters);
        postData[config.csrfName] = config.csrfHash;

        $.post(config.queueUrl, postData)
            .done(function (json) {
                if (!json.job_id) {
                    showModalError(json.error || 'Gagal membuat job export.');
                    return;
                }
                pollStatus(config, json.job_id, 0);
            })
            .fail(function (xhr) {
                let msg = (xhr.responseJSON && xhr.responseJSON.error) ? xhr.responseJSON.error : 'Gagal membuat job export. Server mungkin sedang sibuk, coba lagi.';
                showModalError(msg);
            });
    }

    // Tombol PERTAMA: cuma hitung baris (ringan) dan render tombol kedua.
    // config: { dataUrl, queueUrl, statusUrl, downloadUrl, csrfName, csrfHash,
    //           filters: {min_date,max_date,id_bsu,kecamatan,kelurahan,rw}, summaryContainer,
    //           requireKecamatan (opsional, default true -- set false utk rekap_kecamatan,
    //           yang isinya justru perbandingan SEMUA kecamatan, bukan drill-down ke 1) }
    window.pdfShowExportSummary = function (config) {
        let $wrap = $(config.summaryContainer);
        let requireKecamatan = config.requireKecamatan !== false;

        if (!config.filters.min_date || !config.filters.max_date || (requireKecamatan && !config.filters.kecamatan)) {
            let pesan = requireKecamatan
                ? 'Pilih Kecamatan spesifik (bukan "Semua Kecamatan") dan rentang tanggal (Dari Tanggal dan Sampai Tanggal) dulu sebelum export PDF.'
                : 'Pilih rentang tanggal (Dari Tanggal dan Sampai Tanggal) dulu sebelum export PDF.';
            $wrap.removeClass('d-none').html(
                '<div class="alert alert-warning mb-3"><i class="ri-error-warning-line me-1"></i> ' + pesan + '</div>'
            );
            return;
        }

        $wrap.removeClass('d-none').html(
            '<div class="alert alert-light border mb-3"><span class="spinner-border spinner-border-sm text-danger me-2"></span>Menghitung data...</div>'
        );

        let countQuery = $.param($.extend({ draw: 1, start: 0, length: 1 }, config.filters));

        $.get(config.dataUrl + '?' + countQuery)
            .done(function (json) {
                let total = json.recordsFiltered != null ? json.recordsFiltered : (json.data ? json.data.length : 0);
                if (total <= 0) {
                    $wrap.html('<div class="alert alert-info mb-3"><i class="ri-information-line me-1"></i> Tidak ada data yang cocok dengan filter ini.</div>');
                    return;
                }
                if (total > MAX_EXPORT_ROWS) {
                    $wrap.html(
                        '<div class="alert alert-warning mb-3">' +
                            '<i class="ri-error-warning-line me-1"></i> Ditemukan <strong>' + total + '</strong> baris data (' +
                            fmtDate(config.filters.min_date) + ' &ndash; ' + fmtDate(config.filters.max_date) + ') -- ' +
                            'terlalu banyak untuk di-export sekaligus (maksimum ' + MAX_EXPORT_ROWS + ' baris). ' +
                            'Persempit rentang tanggal atau tambahkan filter lain dulu.' +
                        '</div>'
                    );
                    return;
                }
                $wrap.html(
                    '<div class="alert alert-light border d-flex align-items-center justify-content-between flex-wrap gap-2 mb-3">' +
                        '<div><i class="ri-file-pdf-2-line text-danger me-1"></i> Ditemukan <strong>' + total + '</strong> baris data untuk rentang ' +
                        fmtDate(config.filters.min_date) + ' &ndash; ' + fmtDate(config.filters.max_date) + '</div>' +
                        '<button type="button" class="btn btn-danger btn-sm" id="btn-preview-export-pdf"><i class="ri-eye-line me-1"></i> Preview &amp; Export PDF</button>' +
                    '</div>'
                );
                $wrap.off('click', '#btn-preview-export-pdf').on('click', '#btn-preview-export-pdf', function () {
                    generatePdf(config);
                });
            })
            .fail(function () {
                $wrap.html('<div class="alert alert-danger mb-3"><i class="ri-error-warning-line me-1"></i> Gagal memuat ringkasan data. Coba lagi.</div>');
            });
    };
})();
