package sugarcubes

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ---------- media (song + photo) ----------

var mediaTypes = map[string]map[string]string{
	"photo":     {"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"},
	"cover":     {"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"},
	"character": {"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"},
	"weather":   {"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"},
	"song":      {"audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/x-m4a": ".m4a", "audio/aac": ".aac", "audio/ogg": ".ogg", "audio/wav": ".wav", "audio/x-wav": ".wav", "audio/wave": ".wav"},
}

var mediaLimits = map[string]int64{"photo": 15 << 20, "cover": 15 << 20, "character": 15 << 20, "weather": 15 << 20, "song": 25 << 20}

// sniffType detects the real file type, falling back to the extension for audio Go can't sniff (m4a/aac).
func sniffType(kind string, head []byte, filename string) string {
	ct := http.DetectContentType(head)
	if _, ok := mediaTypes[kind][ct]; ok {
		return ct
	}
	if kind == "song" {
		if len(head) > 11 && string(head[4:8]) == "ftyp" {
			return "audio/mp4"
		}
		switch strings.ToLower(filename[strings.LastIndex(filename, ".")+1:]) {
		case "mp3":
			if len(head) > 2 && (string(head[:3]) == "ID3" || head[0] == 0xFF) {
				return "audio/mpeg"
			}
		case "aac":
			if len(head) > 1 && head[0] == 0xFF {
				return "audio/aac"
			}
		}
	}
	return ""
}

// putMedia uploads a song or cover from a form and replaces the old one.
func (a *App) putMedia(f *Friend, kind string, fh *multipart.FileHeader) error {
	if fh.Size > mediaLimits[kind] {
		return tooBig(kind)
	}
	data, err := readUpload(fh)
	if err != nil {
		return err
	}
	return a.storeMedia(f, kind, fh.Filename, data)
}

func tooBig(kind string) error {
	return fiber.NewError(fiber.StatusBadRequest, "That "+kind+" file is too big (max "+strconv.FormatInt(mediaLimits[kind]>>20, 10)+" MB).")
}

// readUpload reads a multipart file into memory.
func readUpload(fh *multipart.FileHeader) ([]byte, error) {
	file, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// uploadFile checks a file's size and real type and puts it in storage.
func (a *App) uploadFile(f *Friend, kind, filename string, data []byte) (string, error) {
	if a.media == nil {
		return "", fiber.NewError(fiber.StatusServiceUnavailable, "Storage isn't configured (set SUPABASE_URL and SUPABASE_SERVICE_KEY).")
	}
	if int64(len(data)) > mediaLimits[kind] {
		return "", tooBig(kind)
	}
	ct := sniffType(kind, data[:min(len(data), 512)], filename)
	if ct == "" {
		if kind == "song" {
			return "", fiber.NewError(fiber.StatusBadRequest, "Use an MP3, M4A, AAC, OGG or WAV file for the song.")
		}
		return "", fiber.NewError(fiber.StatusBadRequest, "Use a JPG, PNG, WebP or GIF image for the "+kind+".")
	}
	rnd := make([]byte, 6)
	rand.Read(rnd)
	path := kind + "s/" + strconv.FormatInt(f.ID, 10) + "-" + hex.EncodeToString(rnd) + mediaTypes[kind][ct]
	if err := a.media.Upload(path, ct, data); err != nil {
		return "", err
	}
	return path, nil
}

// storeMedia checks, uploads and attaches a song or cover, then deletes the old file.
func (a *App) storeMedia(f *Friend, kind, filename string, data []byte) error {
	path, err := a.uploadFile(f, kind, filename, data)
	if err != nil {
		return err
	}
	if err := a.store.SetMedia(f.ID, kind, path); err != nil {
		a.media.Delete(path)
		return err
	}
	a.media.Delete(f.MediaPath(kind))
	return nil
}

func (a *App) removeMedia(f *Friend, kind string) error {
	old := f.MediaPath(kind)
	if old == "" {
		return nil
	}
	if err := a.store.SetMedia(f.ID, kind, ""); err != nil {
		return err
	}
	if a.media != nil {
		a.media.Delete(old)
	}
	return nil
}

// addPhoto checks, uploads and appends one photo to the letter's strip.
func (a *App) addPhoto(f *Friend, filename string, data []byte) error {
	path, err := a.uploadFile(f, "photo", filename, data)
	if err != nil {
		return err
	}
	if err := a.store.AddPhoto(f.ID, path); err != nil {
		a.media.Delete(path)
		return err
	}
	return nil
}

func (a *App) removePhoto(f *Friend, photoID int64) error {
	path, err := a.store.DeletePhoto(f.ID, photoID)
	if err != nil {
		return fiber.ErrNotFound
	}
	if a.media != nil {
		a.media.Delete(path)
	}
	return nil
}

// deleteAllMedia removes every stored file of a letter (after the letter is deleted).
func (a *App) deleteAllMedia(f *Friend) {
	if a.media == nil {
		return
	}
	for _, k := range MediaKinds {
		a.media.Delete(f.MediaPath(k))
	}
	for _, p := range f.Photos {
		a.media.Delete(p.Path)
	}
}

func (a *App) signedRedirect(c *fiber.Ctx, path string) error {
	u, err := a.media.SignedURL(path, 2*time.Hour)
	if err != nil {
		return err
	}
	c.Set("Cache-Control", "private, no-store")
	return c.Redirect(u, fiber.StatusFound)
}

// mediaFile sends a short-lived link to a letter's song/cover, only to someone who unlocked it (or the admin).
func (a *App) mediaFile(kind string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		f, err := a.friend(c)
		if err != nil {
			return err
		}
		path := f.MediaPath(kind)
		if path == "" || a.media == nil || !(a.unlocked(c, f) || a.isAdmin(c)) {
			return fiber.ErrNotFound
		}
		return a.signedRedirect(c, path)
	}
}

// photoFile sends a short-lived link to one photo of the strip; without an id, the first one.
func (a *App) photoFile(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return err
	}
	if a.media == nil || len(f.Photos) == 0 || !(a.unlocked(c, f) || a.isAdmin(c)) {
		return fiber.ErrNotFound
	}
	path := f.Photos[0].Path
	if id := c.Params("pid"); id != "" {
		path = ""
		for _, p := range f.Photos {
			if strconv.FormatInt(p.ID, 10) == id {
				path = p.Path
			}
		}
		if path == "" {
			return fiber.ErrNotFound
		}
	}
	return a.signedRedirect(c, path)
}

// ---------- form helpers ----------

func formInput(c *fiber.Ctx) FriendInput {
	in := FriendInput{}
	set := func(dst **string, key string) {
		if args := c.Request().PostArgs(); args.Has(key) {
			v := string(args.Peek(key))
			*dst = &v
		} else if mf, err := c.MultipartForm(); err == nil {
			if vs, ok := mf.Value[key]; ok && len(vs) > 0 {
				v := vs[0]
				*dst = &v
			}
		}
	}
	set(&in.Name, "name")
	set(&in.Hint, "hint")
	set(&in.Password, "password")
	set(&in.Letter, "letter")
	set(&in.SongTitle, "song_title")
	set(&in.SongArtist, "song_artist")
	set(&in.SongNote, "song_note")
	set(&in.PhotoNote, "photo_note")
	in.Vibes = pickVibes(func(key string) (string, bool) {
		var v *string
		if set(&v, "vibe_"+key); v == nil {
			return "", false
		}
		return *v, true
	})
	return in
}

// applyUploads handles the optional photo/song files and remove checkboxes on a form submit.
func (a *App) applyUploads(c *fiber.Ctx, f *Friend) error {
	for _, kind := range MediaKinds {
		if fh, err := c.FormFile(kind); err == nil && fh.Size > 0 {
			if err := a.putMedia(f, kind, fh); err != nil {
				return err
			}
		} else if c.FormValue("remove_"+kind) == "1" {
			if err := a.removeMedia(f, kind); err != nil {
				return err
			}
		}
	}
	if mf, err := c.MultipartForm(); err == nil {
		for _, id := range mf.Value["remove_photo"] {
			pid, _ := strconv.ParseInt(id, 10, 64)
			if err := a.removePhoto(f, pid); err != nil {
				return err
			}
		}
		for _, fh := range append(mf.File["photos"], mf.File["photo"]...) {
			if fh.Size == 0 {
				continue
			}
			data, err := readUpload(fh)
			if err == nil {
				err = a.addPhoto(f, fh.Filename, data)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- admin web pages ----------

func (a *App) admin(c *fiber.Ctx) error {
	if !a.isAdmin(c) {
		return a.render(c, "admin", fiber.Map{"Title": "Writing Desk", "Login": true,
			"Error": c.Query("wrong") == "1", "Disabled": a.adminPass == ""})
	}
	friends, err := a.store.Friends()
	if err != nil {
		return err
	}
	replies, err := a.store.Replies(0)
	if err != nil {
		return err
	}
	resting, err := a.store.Maintenance()
	if err != nil {
		return err
	}
	return a.render(c, "admin", fiber.Map{"Title": "Writing Desk", "Friends": friends, "Replies": replies, "Resting": resting,
		"Notice": c.Query("ok"), "NoStorage": a.media == nil})
}

func (a *App) adminLogin(c *fiber.Ctx) error {
	pw := c.FormValue("password")
	if a.adminPass == "" || subtle.ConstantTimeCompare([]byte(pw), []byte(a.adminPass)) != 1 {
		return c.Redirect("/admin?wrong=1", fiber.StatusSeeOther)
	}
	a.setSession(c, "sc_admin", "admin", 7*24*time.Hour)
	return c.Redirect("/admin", fiber.StatusSeeOther)
}

func (a *App) adminLogout(c *fiber.Ctx) error {
	a.clearSession(c, "sc_admin")
	return c.Redirect("/admin", fiber.StatusSeeOther)
}

func (a *App) adminCreate(c *fiber.Ctx) error {
	f, err := a.store.CreateFriend(formInput(c))
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	if err := a.applyUploads(c, f); err != nil {
		return err
	}
	return c.Redirect("/admin?ok=created", fiber.StatusSeeOther)
}

func (a *App) adminFriend(c *fiber.Ctx) (*Friend, error) {
	id, _ := strconv.ParseInt(c.Params("id"), 10, 64)
	f, err := a.store.FriendByID(id)
	if err != nil {
		return nil, fiber.ErrNotFound
	}
	return f, nil
}

func (a *App) adminEdit(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return err
	}
	replies, err := a.store.Replies(f.ID)
	if err != nil {
		return err
	}
	return a.render(c, "edit", fiber.Map{"Title": "Edit " + f.Name, "Friend": f, "Replies": replies, "NoStorage": a.media == nil})
}

func (a *App) adminUpdate(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return err
	}
	if err := a.store.UpdateFriend(f.ID, formInput(c)); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	if err := a.applyUploads(c, f); err != nil {
		return err
	}
	return c.Redirect("/admin?ok=saved", fiber.StatusSeeOther)
}

func (a *App) adminDelete(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return err
	}
	if err := a.store.DeleteFriend(f.ID); err != nil {
		return err
	}
	a.deleteAllMedia(f)
	return c.Redirect("/admin?ok=deleted", fiber.StatusSeeOther)
}

// ---------- admin JSON API ----------
//
// Auth: "Authorization: Bearer <ADMIN_API_TOKEN>".
//
//   GET    /api/admin/friends              list letters
//   POST   /api/admin/friends              create (JSON or multipart; multipart may include photo/song files)
//   GET    /api/admin/friends/:id          one letter + its replies
//   PATCH  /api/admin/friends/:id          update any fields (JSON or multipart)
//   DELETE /api/admin/friends/:id          delete letter, replies and media
//   POST   /api/admin/friends/:id/photos   add photos to the strip (multipart field "file", repeatable)
//   DELETE /api/admin/friends/:id/photos/:pid
//   PUT    /api/admin/friends/:id/cover    upload/replace album cover (multipart field "file")
//   DELETE /api/admin/friends/:id/cover
//   PUT/DELETE the same way for /character and /weather pictures
//   PUT    /api/admin/friends/:id/song     upload/replace song (multipart field "file")
//   DELETE /api/admin/friends/:id/song
//   PUT    /api/admin/maintenance          {"on": true} hides the letters behind the maintenance page
//   GET    /api/admin/replies              all replies, newest first

func (a *App) requireAPI(c *fiber.Ctx) error {
	tok := strings.TrimPrefix(c.Get("Authorization"), "Bearer ")
	if a.apiToken == "" {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "ADMIN_API_TOKEN is not set"})
	}
	if subtle.ConstantTimeCompare([]byte(tok), []byte(a.apiToken)) != 1 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
	}
	return c.Next()
}

func apiErr(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
	}
	return c.Status(code).JSON(fiber.Map{"error": err.Error()})
}

func (a *App) apiInput(c *fiber.Ctx) (FriendInput, error) {
	if strings.HasPrefix(c.Get("Content-Type"), "application/json") {
		var in FriendInput
		if err := c.BodyParser(&in); err != nil {
			return in, fiber.NewError(fiber.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return in, nil
	}
	return formInput(c), nil
}

func (a *App) mountAPI(r fiber.Router) {
	r.Put("/maintenance", func(c *fiber.Ctx) error {
		var in struct {
			On bool `json:"on"`
		}
		if err := c.BodyParser(&in); err != nil {
			return apiErr(c, fiber.NewError(fiber.StatusBadRequest, "invalid JSON: "+err.Error()))
		}
		if err := a.store.SetMaintenance(in.On); err != nil {
			return apiErr(c, err)
		}
		return c.JSON(fiber.Map{"on": in.On})
	})
	r.Get("/friends", func(c *fiber.Ctx) error {
		fs, err := a.store.Friends()
		if err != nil {
			return apiErr(c, err)
		}
		return c.JSON(fs)
	})
	r.Post("/friends", func(c *fiber.Ctx) error {
		in, err := a.apiInput(c)
		if err != nil {
			return apiErr(c, err)
		}
		f, err := a.store.CreateFriend(in)
		if err != nil {
			return apiErr(c, fiber.NewError(fiber.StatusBadRequest, err.Error()))
		}
		if err := a.applyUploads(c, f); err != nil {
			return apiErr(c, err)
		}
		f, _ = a.store.FriendByID(f.ID)
		return c.Status(fiber.StatusCreated).JSON(f)
	})
	r.Get("/friends/:id", func(c *fiber.Ctx) error {
		f, err := a.adminFriend(c)
		if err != nil {
			return apiErr(c, err)
		}
		reps, err := a.store.Replies(f.ID)
		if err != nil {
			return apiErr(c, err)
		}
		return c.JSON(fiber.Map{"friend": f, "replies": reps})
	})
	r.Patch("/friends/:id", func(c *fiber.Ctx) error {
		f, err := a.adminFriend(c)
		if err != nil {
			return apiErr(c, err)
		}
		in, err := a.apiInput(c)
		if err != nil {
			return apiErr(c, err)
		}
		if err := a.store.UpdateFriend(f.ID, in); err != nil {
			return apiErr(c, fiber.NewError(fiber.StatusBadRequest, err.Error()))
		}
		if err := a.applyUploads(c, f); err != nil {
			return apiErr(c, err)
		}
		f, _ = a.store.FriendByID(f.ID)
		return c.JSON(f)
	})
	r.Delete("/friends/:id", func(c *fiber.Ctx) error {
		f, err := a.adminFriend(c)
		if err != nil {
			return apiErr(c, err)
		}
		if err := a.store.DeleteFriend(f.ID); err != nil {
			return apiErr(c, err)
		}
		a.deleteAllMedia(f)
		return c.SendStatus(fiber.StatusNoContent)
	})
	for _, kind := range MediaKinds {
		kind := kind
		r.Put("/friends/:id/"+kind, func(c *fiber.Ctx) error {
			f, err := a.adminFriend(c)
			if err != nil {
				return apiErr(c, err)
			}
			fh, err := c.FormFile("file")
			if err != nil {
				return apiErr(c, fiber.NewError(fiber.StatusBadRequest, `send the file as multipart field "file"`))
			}
			if err := a.putMedia(f, kind, fh); err != nil {
				return apiErr(c, err)
			}
			f, _ = a.store.FriendByID(f.ID)
			return c.JSON(f)
		})
		r.Delete("/friends/:id/"+kind, func(c *fiber.Ctx) error {
			f, err := a.adminFriend(c)
			if err != nil {
				return apiErr(c, err)
			}
			if err := a.removeMedia(f, kind); err != nil {
				return apiErr(c, err)
			}
			return c.SendStatus(fiber.StatusNoContent)
		})
	}
	// Photos: POST adds every multipart "file" field to the strip.
	r.Post("/friends/:id/photos", func(c *fiber.Ctx) error {
		f, err := a.adminFriend(c)
		if err != nil {
			return apiErr(c, err)
		}
		mf, err := c.MultipartForm()
		if err != nil || len(mf.File["file"]) == 0 {
			return apiErr(c, fiber.NewError(fiber.StatusBadRequest, `send the photos as multipart field "file" (repeat it for more)`))
		}
		for _, fh := range mf.File["file"] {
			data, err := readUpload(fh)
			if err == nil {
				err = a.addPhoto(f, fh.Filename, data)
			}
			if err != nil {
				return apiErr(c, err)
			}
		}
		f, _ = a.store.FriendByID(f.ID)
		return c.JSON(f)
	})
	r.Delete("/friends/:id/photos/:pid", func(c *fiber.Ctx) error {
		f, err := a.adminFriend(c)
		if err != nil {
			return apiErr(c, err)
		}
		pid, _ := strconv.ParseInt(c.Params("pid"), 10, 64)
		if err := a.removePhoto(f, pid); err != nil {
			return apiErr(c, err)
		}
		return c.SendStatus(fiber.StatusNoContent)
	})
	r.Get("/replies", func(c *fiber.Ctx) error {
		reps, err := a.store.Replies(0)
		if err != nil {
			return apiErr(c, err)
		}
		return c.JSON(reps)
	})
}
