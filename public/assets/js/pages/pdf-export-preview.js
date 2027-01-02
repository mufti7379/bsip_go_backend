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

    function escHtml(v) {
        return $('<div>').text(v == null ? '' : String(v)).html();
    }

    function showModalError(message, detail) {
        let $body   = $('#pdfExportModalBody');
        let $footer = $('#pdfExportModalFooter');
        let extra   = detail ? '<br><small class="text-muted">' + escHtml(detail) + '</small>' : '';
        $body.html('<div class="alert alert-danger mb-0"><i class="ri-error-warning-line me-1"></i> ' + escHtml(message) + extra + '</div>');
        $footer.html('<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Tutup</button>');
    }

    function openPdfPreviewModal(previewUrl, downloadUrl, titleText) {
        resetModalSize();
        let $modal  = $('#modalPdfExportPreview');
        let $body   = $('#pdfExportModalBody');
        let $footer = $('#pdfExportModalFooter');
        if (titleText) {
            $modal.find('.modal-title').html('<i class="ri-file-pdf-line me-1 text-danger"></i> ' + $('<div>').text(titleText).html());
        } else {
            $modal.find('.modal-title').html('<i class="ri-file-pdf-line me-1 text-danger"></i> Preview Export PDF');
        }

        $modal.find('.modal-dialog')
            .removeClass('modal-lg modal-dialog-centered')
            .addClass('modal-xl modal-dialog-scrollable');

        $body.html(
            '<div class="position-relative" style="min-height:75vh;">' +
                '<div id="pdfIframeLoading" class="position-absolute top-50 start-50 translate-middle text-center">' +
                    '<div class="spinner-border text-danger" role="status"></div>' +
                    '<p class="mt-2 mb-0 small text-muted">Memuat preview PDF...</p>' +
                '</div>' +
                '<iframe id="pdfPreviewFrame" src="' + previewUrl + '" style="width:100%; height:75vh; border:1px solid #e9ecef; border-radius:6px; background:#525659;"></iframe>' +
            '</div>'
        );
        $('#pdfPreviewFrame').on('load', function () {
            $('#pdfIframeLoading').fadeOut(150);
        });

        let dlHref = downloadUrl || (previewUrl + (previewUrl.indexOf('?') >= 0 ? '&download=1' : '?download=1'));
        $footer.html(
            '<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Tutup</button>' +
            '<button type="button" class="btn btn-primary" id="btn-print-pdf-preview"><i class="ri-printer-line me-1"></i> Cetak PDF</button>' +
            '<a href="' + dlHref + '" class="btn btn-danger"><i class="ri-download-line me-1"></i> Unduh PDF</a>'
        );
        $footer.off('click', '#btn-print-pdf-preview').on('click', '#btn-print-pdf-preview', function () {
            let frame = document.getElementById('pdfPreviewFrame');
            try {
                if (frame && frame.contentWindow) {
                    frame.contentWindow.focus();
                    frame.contentWindow.print();
                    return;
                }
            } catch (e) {}
            window.open(previewUrl, '_blank');
        });

        bootstrap.Modal.getOrCreateInstance(document.getElementById('modalPdfExportPreview')).show();
    }

    window.pdfOpenPreviewModal = openPdfPreviewModal;

    function showPdfReady(config, jobId) {
        let previewUrl  = config.downloadUrl + '/' + jobId;
        let downloadUrl = previewUrl + '?download=1';
        openPdfPreviewModal(previewUrl, downloadUrl, 'Preview Export PDF');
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
                    showModalError(
                        json.error_message ? 'Gagal membuat PDF.' : 'Gagal membuat PDF. Server mungkin sedang sibuk, coba lagi.',
                        json.error_message || ''
                    );
                    return;
                }
                if (attempt >= MAX_POLL_ATTEMPTS) {
                    showModalError('Export PDF masih diproses tapi sudah terlalu lama ditunggu. Coba buka lagi beberapa saat lagi.');
                    return;
                }
                $('#pdfWorkerStatusText').text('Memproses PDF melalui worker (Job #' + jobId + ', status: ' + (json.status || 'pending') + ')...');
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

        $body.html('<div class="text-center py-4"><div class="spinner-border text-danger" role="status"></div><p id="pdfWorkerStatusText" class="mt-2 mb-0 text-muted">Mengantrekan PDF ke worker, mohon tunggu...</p></div>');
        $footer.html('<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Batal</button>');
        modal.show();

        let liveCsrf = (typeof window.getCsrfToken === 'function' && window.getCsrfToken()) || config.csrfHash;
        let postData = $.extend({}, config.filters);
        postData[config.csrfName] = liveCsrf;

        $.ajax({
            url: config.queueUrl,
            type: 'POST',
            data: postData,
            headers: liveCsrf ? { 'X-CSRF-TOKEN': liveCsrf } : {}
        })
            .done(function (json) {
                if (!json.job_id) {
                    showModalError(json.error || 'Gagal membuat job export.');
                    return;
                }
                $('#pdfWorkerStatusText').text('Memproses PDF melalui worker (Job #' + json.job_id + ')...');
                pollStatus(config, json.job_id, 0);
            })
            .fail(function (xhr) {
                let msg = (xhr.responseJSON && xhr.responseJSON.error) ? xhr.responseJSON.error : 'Gagal membuat job export. Server mungkin sedang sibuk, coba lagi.';
                showModalError(msg);
            });
    }

    window.pdfQueueAndPreview = generatePdf;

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
                '<div class="alert alert-warning alert-dismissible fade show mb-3" role="alert">' +
                    '<i class="ri-error-warning-line me-1"></i> ' + pesan +
                    '<button type="button" class="btn-close" data-bs-dismiss="alert" aria-label="Close"></button>' +
                '</div>'
            );
            if (typeof Swal !== 'undefined') {
                Swal.fire({
                    icon: 'warning',
                    title: 'Filter Belum Lengkap',
                    text: pesan,
                    confirmButtonText: 'Mengerti',
                    confirmButtonColor: '#0f9cf3'
                });
            }
            return;
        }
        if (config.filters.min_date > config.filters.max_date) {
            let pesanTgl = 'Rentang tanggal tidak valid: "Dari Tanggal" tidak boleh lebih besar dari "Sampai Tanggal".';
            $wrap.removeClass('d-none').html(
                '<div class="alert alert-warning alert-dismissible fade show mb-3" role="alert">' +
                    '<i class="ri-error-warning-line me-1"></i> ' + pesanTgl +
                    '<button type="button" class="btn-close" data-bs-dismiss="alert" aria-label="Close"></button>' +
                '</div>'
            );
            if (typeof Swal !== 'undefined') {
                Swal.fire({ icon: 'warning', title: 'Rentang Tanggal Tidak Valid', text: pesanTgl, confirmButtonText: 'Mengerti', confirmButtonColor: '#0f9cf3' });
            }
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
