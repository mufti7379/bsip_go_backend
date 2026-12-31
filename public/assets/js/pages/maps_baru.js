<script>
    // 1. Inisialisasi Peta (Koordinat Pusat: Bekasi)
    const map = L.map('map').setView([-6.2383, 106.9756], 13);

    // 2. Tile Layer (Basemap)
    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
        attribution: '&copy; OpenStreetMap'
    }).addTo(map);

    // 3. Data Detail Bank Sampah
    const bankData = [
        {
            name: "Bank Sampah Patriot 3",
            lat: -6.2200,
            lng: 106.9950,
            status: "Online",
            color: "#22c55e", // Hijau
            address: "Jl. Raya Harapan Indah, Bekasi Utara",
            kecamatan: "Kecamatan Bekasi Utara"
        },
        {
            name: "Bank Sampah Patriot 4",
            lat: -6.2450,
            lng: 107.0150,
            status: "Offline",
            color: "#ef4444", // Merah
            address: "Jl. Ahmad Yani No. 10, Bekasi Selatan",
            kecamatan: "Kecamatan Bekasi Selatan"
        }
    ];

    // 4. Menambahkan Pin dan Keterangan Sesuai Gambar
    bankData.forEach(bank => {
        // Membuat Icon Pin Kustom
        const customIcon = L.divIcon({
            className: 'custom-pin',
            html: `
                <div class="relative flex items-center">
                    <div style="background-color: ${bank.color}; 
                                width: 16px; height: 16px; 
                                border-radius: 50%; border: 3px solid white; 
                                box-shadow: 0 2px 4px rgba(0,0,0,0.3);">
                    </div>
                    
                    <div class="ml-2 bg-white px-2 py-1 rounded shadow-md border border-gray-200" 
                         style="min-width: 150px; pointer-events: none;">
                        <div class="flex justify-between items-center gap-2">
                            <span class="text-[10px] font-bold text-gray-800">${bank.name}</span>
                            <span class="text-[8px] px-1 rounded flex items-center" 
                                  style="background-color: ${bank.color}22; color: ${bank.color}; border: 1px solid ${bank.color}">
                                ● ${bank.status}
                            </span>
                        </div>
                        <p class="text-[8px] text-gray-500 leading-tight mt-0.5">${bank.address}</p>
                        <p class="text-[8px] text-gray-400 font-semibold">${bank.kecamatan}</p>
                    </div>
                </div>
            `,
            iconSize: [180, 40],
            iconAnchor: [8, 8]
        });

        // Menaruh Marker di Peta
        const marker = L.marker([bank.lat, bank.lng], { icon: customIcon }).addTo(map);

        // Menambahkan Popup Interaktif saat Pin diklik
        marker.bindPopup(`
            <div class="text-center">
                <strong class="text-emerald-800">${bank.name}</strong><br>
                <span class="text-xs text-gray-600">${bank.address}</span><br>
                <button class="mt-2 bg-emerald-500 text-white text-[10px] px-2 py-1 rounded" 
                        onclick="window.open('https://www.google.com/maps?q=${bank.lat},${bank.lng}')">
                    Buka di Google Maps
                </button>
            </div>
        `);
    }); 

    // Data bank sampah
const bankInfo = {
    name: "Bank Sampah Patriot 3",
    status: "Online",
    address: "Jl. Ahmad Yani No. 10, Bekasi Selatan",
    kecamatan: "Kecamatan Bekasi Selatan",
    coords: [-6.2383, 106.9756]
};

// Buat HTML untuk Marker Kustom
const customMarkup = `
    <div class="custom-marker-container">
        <div class="map-label-box">
            <div class="label-header">
                <span class="label-title">${bankInfo.name}</span>
                <div class="status-badge">
                    <div class="dot-online"></div>
                    ${bankInfo.status}
                </div>
            </div>
            <div class="label-address">
                ${bankInfo.address}<br>
                ${bankInfo.kecamatan}
            </div>
        </div>
        <div class="green-pin"></div>
    </div>
`;

// Buat icon Leaflet dari HTML di atas
const customIcon = L.divIcon({
    html: customMarkup,
    className: 'dummy-class', // Hilangkan style default Leaflet
    iconSize: [250, 100],
    iconAnchor: [50, 90] // Mengatur agar pin pas menunjuk lokasi
});

// Tambahkan ke peta
L.marker(bankInfo.coords, { icon: customIcon }).addTo(map);
</script>