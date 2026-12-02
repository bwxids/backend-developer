# AI_LOG.md

Ringkasan cara kamu bekerja dengan AI. Tidak perlu menyalin semua percakapan;
cukup bagian yang penting.

## Tools yang dipakai

- Claude Code (ekstensi VS Code), model Claude Opus 5.5, dengan skill `ponytail` level lite
  (perubahan sekecil mungkin yang tetap lengkap).

## Prompt penting

| # | Tujuan | Ringkasan prompt | Hasil |
| --- | --- | --- | --- |
| 1 | Orientasi awal | `/ponytail lite` — "Baca ketentuan pada file README.md dan catat prompt penting dan koreksi yang saya lakukan terhadap anda di AI_LOG.md." | AI membaca README, AGENTS.md, DECISIONS.md; mengisi bagian Tools dan log ini. |
| 2 | Perencanaan | "baca docs/requirements.md dan buat rencana implementasi" | AI membaca requirements + seluruh kode; menemukan bug `Program.Aktif` (tanggal akhir eksklusif), cap Rp500.000, isu konkurensi kuota/idempotensi, dan anomali `sample-data.json`; menyusun rencana bertahap per commit. |
| 3 | Implementasi | "lanjut, pakai kolom terpakai. dan langsung commit dan push ketika selesai" | AI mengimplementasikan migrasi 002, `/insentif/validasi`, `/tagihan/{kode_bayar}/bayar` + idempotensi, test unit/handler/konkuren, dan DECISIONS.md. |
| 4 | Verifikasi | "pgrun sudah READY, jalankan test" | Port 5434 ternyata kosong; AI memakai service PostgreSQL resmi (5433) yang akhirnya selesai terpasang. Semua test lulus, test konkuren diulang 10x stabil. `-race` tidak bisa (butuh cgo/gcc). |
| 5 | Uji manual | "jalankan server dan coba endpoint dengan curl" | Migrasi + seed ke DB lokal, tambah program `DEMO10` (hanya di DB lokal, karena program contoh sudah kedaluwarsa per 2026-12-02); 13 skenario curl sesuai harapan: sukses, replay identik (NTPD sama), key dipakai, lunas, sudah dipakai WP, kedaluwarsa. |
| 6 | Review | "review semua perubahan sebelum dikumpulkan" lalu "perbaiki nomor 1" | Review menemukan lock baris program ditahan lebih lama dari klaim D5; UPDATE kuota dipindah ke perintah terakhir sebelum commit dan D5 dikoreksi. |

## Koreksi terhadap AI

Kapan output AI salah, kurang, atau tidak sesuai pola repo, dan bagaimana
kamu mengetahuinya serta memperbaikinya.

| # | Apa yang salah dari AI | Bagaimana kamu tahu | Perbaikan |
| --- | --- | --- | --- |
| 1 | AI hendak menulis kode tanpa bisa menjalankan test (Go/Docker/PostgreSQL tidak terpasang), padahal AGENTS.md mewajibkan test hijau sebelum commit | AI bertanya; saya pilih instal toolchain via winget | Go dipasang; installer PostgreSQL tersangkut, test DB dijalankan setelah database tersedia |