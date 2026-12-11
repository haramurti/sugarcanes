# Sugar Cubes 🧊

Little letters for friends. Each friend has their own page locked with a password. Inside: a letter, our best photo, and a song that reminds me of them, plus a form to write back.

Go + Fiber. Database and file storage both live in **one Supabase project** (Postgres + Storage).

## 1. Set up Supabase

1. Create a project at supabase.com.
2. **Storage → New bucket** → name it `sugarcubes`, keep it **private** (don't tick "Public bucket").
3. Copy into `.env` (see `.env.example`):
   - `DATABASE_URL` — Project Settings → Database → Connection string (URI)
   - `SUPABASE_URL` and `SUPABASE_SERVICE_KEY` (the `service_role` key) — Project Settings → API

Tables are created automatically the first time the app starts.

## 2. Run locally

```bash
go run ./cmd/server
```

The server reads `.env` by itself. Local and Vercel use the same Supabase, so anything you write or upload locally shows up on the live site right away.

- `http://localhost:3000` — friends type their code here
- `http://localhost:3000/admin` — Writing Desk: write letters, upload song + photo, read replies

Photos and songs are never public. The app checks the friend unlocked the letter, then hands out a link to the file that expires after 2 hours.

## Add many letters at once

Make one folder per friend inside `letters/` (it's in `.gitignore`, so nothing here goes to GitHub):

```
letters/
  Rara/
    letter.txt              the letter, empty line between paragraphs
    info.txt                code: kopi-susu   (+ optional song_title, song_artist, song_note, photo_note, character, weather; pictures go in character.jpg and weather.jpg)
    Artist - Title.mp3      one song; "Artist - Title" fills in title + artist
    1.jpg, 2.jpg, …         photos for the photo strip (any names, filename order)
    cover.jpg               album cover (optional: found on iTunes if missing)
```

```bash
go run ./cmd/import -n    # preview
go run ./cmd/import       # create / update everything
```

**Songs only?** Drop them straight into `letters/` named `Title - Artist - Recipient.mp3`, e.g. `Evaluasi - Hindia - Rara.mp3`. Each goes to that friend's letter (folder or one written in `/admin`), with title and artist filled in. An image with the same name (`Evaluasi - Hindia - Rara.jpg`) becomes its album cover; without one, the cover is looked up on iTunes (`-no-itunes` turns that off).

Run it again after editing: letters are updated, and only songs or photos that changed are uploaded again. `letters/_example` shows the format.

## 3. Admin API

Every request needs `Authorization: Bearer $ADMIN_API_TOKEN`.

| Method | Path | What |
| --- | --- | --- |
| GET | `/api/admin/friends` | list letters |
| POST | `/api/admin/friends` | create (JSON, or multipart with `photo`/`song` files) |
| GET | `/api/admin/friends/:id` | one letter + its replies |
| PATCH | `/api/admin/friends/:id` | update any field |
| DELETE | `/api/admin/friends/:id` | delete letter, replies, files |
| PUT | `/api/admin/friends/:id/photo` | upload/replace photo (multipart field `file`) |
| DELETE | `/api/admin/friends/:id/photo` | remove photo |
| PUT | `/api/admin/friends/:id/song` | upload/replace song (multipart field `file`) |
| DELETE | `/api/admin/friends/:id/song` | remove song |
| GET | `/api/admin/replies` | all replies, newest first |

Fields: `name`, `password`, `hint`, `letter`, `song_title`, `song_artist`, `song_note`, `photo_note`, `vibes` (an object with `character` and/or `weather`).

```bash
API=http://localhost:3000/api/admin; T="Authorization: Bearer $ADMIN_API_TOKEN"

# write a letter
curl -H "$T" -H 'Content-Type: application/json' $API/friends -d '{
  "name": "Aysek", "password": "gula", "hint": "our favourite snack",
  "letter": "Hi you.\n\nThank you for everything.",
  "song_title": "Our Song", "song_artist": "Someone", "song_note": "Every drive home."
}'

# add the song and photo (id from the response above)
curl -H "$T" -X PUT -F file=@song.mp3 $API/friends/1/song
curl -H "$T" -X PUT -F file=@us.jpg   $API/friends/1/photo

# read replies
curl -H "$T" $API/replies
```

Songs: MP3, M4A, AAC, OGG or WAV, max 25 MB. Photos: JPG, PNG, WebP or GIF, max 15 MB.

## Deploy to Vercel

Vercel's Go preset finds `cmd/server/main.go` and runs it as a normal server, same as locally.

1. On vercel.com: **Add New → Project**, import this GitHub repo. Framework preset: **Go**. Leave build settings empty.
2. In **Settings → Environment Variables**, add the values from your `.env`, plus:

   | Name | Value |
   |---|---|
   | `DATABASE_URL`, `SUPABASE_URL`, `SUPABASE_SERVICE_KEY`, `SUPABASE_BUCKET` | same as `.env` |
   | `ADMIN_PASSWORD`, `ADMIN_API_TOKEN`, `SESSION_SECRET`, `SENDER_NAME` | same as `.env` |
   | `COOKIE_SECURE` | `true` |
   | `PROXY_HEADER` | `X-Forwarded-For` |
   | `APP_TZ` | `Asia/Jakarta` |

3. Deploy. Every push to `main` redeploys.

**Upload songs and photos from your local server.** Vercel refuses request bodies over 4.5 MB, so big uploads through the live `/admin` fail. Run `go run ./cmd/server`, upload at `localhost:3000/admin`, and the live site has it immediately (same database and bucket).

## Deploy with Docker (Render, Railway, Fly…)

The app no longer stores anything on its own disk, so any Docker host works (Fly.io, Railway, Render, a VPS). No volume needed.

```bash
fly launch --no-deploy
fly secrets set DATABASE_URL=... SUPABASE_URL=... SUPABASE_SERVICE_KEY=... \
  ADMIN_PASSWORD=... ADMIN_API_TOKEN=$(openssl rand -hex 32) SESSION_SECRET=$(openssl rand -hex 32) \
  SENDER_NAME=N PROXY_HEADER=Fly-Client-IP
fly deploy
```
