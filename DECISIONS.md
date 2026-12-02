# DECISIONS.md

Catat setiap keputusan penting, terutama saat requirement tidak jelas, saling
bertentangan, atau tidak cocok dengan data. Satu entri per keputusan.

## Template

### D1 — Judul singkat

- **Masalah:** apa yang tidak jelas / bertentangan, dan di mana kamu menemukannya
- **Opsi:** opsi yang kamu pertimbangkan
- **Keputusan:** apa yang kamu pilih
- **Alasan:** kenapa, termasuk risiko atau hal yang perlu dikonfirmasi ke stakeholder

---

### D1 — `berlaku_sampai` inklusif; kode lama `Program.Aktif` salah

- **Masalah:** requirements §4 menulis program berlaku "dari `berlaku_mulai` sampai dengan `berlaku_sampai`", tetapi `Program.Aktif` memakai `tanggal.Before(p.BerlakuSampai)` sehingga hari terakhir dianggap tidak berlaku. Test lama tidak menguji tanggal akhir.
- **Opsi:** ikuti kode (eksklusif) / ikuti requirements (inklusif).
- **Keputusan:** inklusif. `Aktif` diperbaiki dan ditambah test baru `TestProgramAktifIncludesLastDay`; test lama tidak diubah dan tetap lulus.
- **Alasan:** requirements adalah sumber kebenaran; "sampai dengan" lazim berarti termasuk. Program PBB10 berakhir tepat di tanggal jatuh tempo, WP yang bayar pada hari itu wajib dapat potongan.

### D2 — Tanggal bisnis = tanggal kalender WIB saat server memproses

- **Masalah:** server/DB berjalan UTC; pukul 00.00–06.59 WIB tanggal UTC masih hari sebelumnya.
- **Keputusan:** masa berlaku program dan denda dihitung dari `clock.TanggalWIB(clock.Now())` saat request diproses (untuk bayar: saat server mencatat, bukan saat dana diterima bank — tidak ada data waktu bank di request). Test mencakup 23.30 WIB hari terakhir (masih berlaku) dan 00.30 WIB hari berikutnya (kedaluwarsa).
- **Risiko:** jika gateway retry melewati tengah malam, validasi dan bayar bisa beda hasil; perlu konfirmasi apakah perlu field waktu transaksi dari bank.

### D3 — Batas potongan Rp500.000 juga berlaku saat `maks_potongan` NULL

- **Masalah:** `maks_potongan` boleh NULL di skema/data contoh, sedangkan Peraturan membatasi Rp500.000 per tagihan apa pun programnya.
- **Keputusan:** potongan = `min(nilai program, maks_potongan jika ada, 500.000, pokok)`. Contoh: PBB10 pada pokok 12.500.000 → potongan 500.000, bukan 1.250.000.
- **Alasan:** §4 aturan 2 & 3.

### D4 — Pembulatan potongan PERSEN ke bawah

- **Masalah:** requirements tidak menyebut pembulatan; 10% × 1.234.567 = 123.456,7.
- **Keputusan:** dibulatkan ke bawah (`pokok*nilai/100` integer), sama dengan perhitungan denda yang sudah ada.
- **Alasan:** konsisten dan tidak pernah memberi potongan melebihi persentase yang diumumkan. Perlu konfirmasi ke Bidang Pendapatan.

### D5 — Kuota & "sekali per WP" dijaga database, bukan hanya cek di aplikasi

- **Masalah:** §1 ribuan request per detik; §4 aturan 5–6 harus benar "dalam kondisi apa pun". Cek-lalu-tulis biasa rawan race.
- **Opsi:** (a) `SELECT ... FOR UPDATE` baris program sepanjang transaksi; (b) kolom `terpakai` + `UPDATE ... SET terpakai = terpakai + 1 WHERE terpakai < kuota` (atomic) dan PK `(kode_insentif, npwpd)` di tabel `pemakaian_insentif`.
- **Keputusan:** (b), lewat migrasi baru `002_pembayaran.sql` (kolom baru, kolom lama tidak diubah), plus `CHECK (terpakai <= kuota)` sebagai pengaman terakhir. Pengecekan tanpa lock tetap dijalankan dulu agar urutan error §7 terpenuhi; di dalam transaksi aturan yang sama dicek ulang secara atomic. Lunas dijaga dengan `UPDATE tagihan ... WHERE status = 'BELUM_BAYAR'`.
- **Alasan:** dibanding (a), lock baris program diambil paling akhir (UPDATE `terpakai` adalah perintah terakhir sebelum commit), tetapi tetap ditahan sampai commit selesai. Akibatnya pembayaran berinsentif untuk program yang sama tetap antre di satu baris: throughput per program ≈ 1 / latensi commit. Jika beban puncak melewati itu, counter dipecah menjadi beberapa baris (shard) yang dijumlahkan saat cek kuota. Kebenaran kuota dibuktikan oleh test konkuren (15 pembayaran paralel, kuota 1 → tepat 1 sukses).
- **Catatan:** `CHECK` membuat admin tidak bisa menurunkan `kuota` di bawah `terpakai` — itu disengaja.

### D6 — Idempotency-Key: urutan cek, arti "body sama", dan race retry

- **Masalah:** urutan pengecekan §7 tidak menyebut header; "body yang sama" tidak didefinisikan; gateway bisa retry saat request pertama belum selesai.
- **Keputusan:**
  - Urutan: format `kode_bayar` (path) → header `Idempotency-Key` → body → replay key → aturan bisnis §7.
  - "Sama" = `kode_bayar` + isi body hasil parse (`kode_insentif`, `jumlah_bayar`) di-hash SHA-256; beda spasi/urutan field tetap dianggap sama. `kode_insentif` tidak ada dan `null` dianggap sama.
  - Key disimpan dalam transaksi pembayaran yang sama (baris pertama yang di-insert), bersama body response persis. Gagal → rollback → key bebas dipakai ulang. Retry paralel menunggu di PK lalu me-replay response yang tersimpan; jika request kalah balapan melihat tagihan sudah LUNAS, key dicek ulang dulu sebelum mengembalikan error.
  - Key bersifat global (bukan per tagihan); key sama untuk tagihan lain → `IDEMPOTENCY_KEY_DIPAKAI`.
- **Risiko:** tabel `idempotency_key` tumbuh terus; perlu job pembersihan (mis. > 30 hari) — belum dibuat.

### D7 — Validasi input endpoint bayar

- **Keputusan:** `jumlah_bayar` wajib dan harus bilangan bulat (desimal/string → `VALIDASI_GAGAL`). `kode_insentif: ""` → `VALIDASI_GAGAL` (bukan dianggap "tanpa insentif"), supaya salah ketik di gateway tidak diam-diam menagih tanpa potongan. Di `/insentif/validasi`, `kode_insentif` wajib.

### D8 — Format NTPD

- **Masalah:** hanya ada contoh `NTPD2509010000001`.
- **Keputusan:** `NTPD` + `YYMMDD` (tanggal WIB) + 7 digit dari sequence PostgreSQL `ntpd_seq` (unik global, tidak reset harian). Nomor bisa loncat jika pembayaran gagal setelah nomor diambil.
- **Risiko:** jika NTPD wajib berurutan tanpa celah atau reset harian, perlu tabel counter per tanggal.

### D9 — Data `docs/sample-data.json` bertentangan dengan aturan

- **Masalah:** `riwayat_pembayaran_2024` (program PBB2024): P0000001 memakai program yang sama dua kali; potongan 1.180.000 melebihi batas Rp500.000; `2024-08-31T16:41:09Z` = 1 Sep 2024 23.41 WIB, yaitu setelah jatuh tempo 31 Agustus.
- **Keputusan:** data riwayat tidak diimpor dan tidak dipakai sebagai acuan; aturan mengikuti requirements v1.3. Sistem lama (SIMPAD v2) kemungkinan menghitung tanggal dalam UTC dan tanpa batas Peraturan — perlu dilaporkan ke stakeholder.
