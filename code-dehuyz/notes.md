<!-- Dibuat otomatis oleh code.dehuyz dan ditulis ulang saat sesi dibuka; perubahan di file ini akan hilang. -->
## Chat antar sesi (code.dehuyz)
Kalau env `CODEDECK_SESSION` ada, kamu jalan di sesi app code.dehuyz; agent lain (claude, omp, agy) bisa aktif di sesi lain.
- `{cli} sessions` — daftar sesi aktif: nama, agent, project, judul.
- `{cli} send <nama-sesi> "<pesan>"` — ketik pesan ke sesi itu lalu Enter. Pesan panjang/multi-baris: `... | {cli} send <nama-sesi> -`.
- Pesan masuk diawali `[pesan dari sesi ...]` beserta perintah balasnya. Balas hanya bila perlu; jangan saling balas tanpa akhir.
