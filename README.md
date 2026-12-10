# Sugar Cubes 🧊

Surat kecil buat teman-teman. Tiap teman punya halaman sendiri yang dikunci password; setelah baca, mereka bisa kirim balasan.

Go + Fiber, SQLite (pure Go, tanpa CGO), template di-embed ke satu binary.

## Jalanin lokal

```bash
ADMIN_PASSWORD=rahasia SENDER_NAME=Neval go run .
```

- `http://localhost:3000` — daftar teman
- `http://localhost:3000/admin` — Meja Tulis: tambah teman + surat, set password, baca balasan

Paragraf surat dipisah satu baris kosong.

## Environment

| Var | Fungsi |
| --- | --- |
| `ADMIN_PASSWORD` | password halaman `/admin` (wajib) |
| `SESSION_SECRET` | kunci tanda tangan cookie (wajib di production, `openssl rand -hex 32`) |
| `SENDER_NAME` | nama penanda tangan surat |
| `DB_PATH` | lokasi file SQLite |
| `COOKIE_SECURE` | `true` di HTTPS |
| `PROXY_HEADER` | header IP asli di belakang proxy (buat rate limit) |

## Deploy

Butuh disk persisten buat file SQLite. Paling gampang **Fly.io**:

```bash
fly launch --no-deploy
fly volumes create data --size 1
# di fly.toml tambahin:  [mounts] source="data" destination="/data"
fly secrets set ADMIN_PASSWORD=... SESSION_SECRET=$(openssl rand -hex 32) SENDER_NAME=Neval PROXY_HEADER=Fly-Client-IP
fly deploy
```

Railway / Render juga bisa pakai `Dockerfile` ini — pasang volume di `/data`.
