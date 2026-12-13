package sugarcubes

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Songs dropped in the admin go straight from the browser to Supabase, because
// Vercel refuses request bodies over about 4.5 MB. The browser asks for a
// one-time upload link, sends the file there, then asks the app to check it and
// attach it to the letter.

var dropTypes = map[string]string{"mp3": "audio/mpeg", "m4a": "audio/mp4", "aac": "audio/aac", "ogg": "audio/ogg", "wav": "audio/wav"}

var errSongType = fiber.NewError(fiber.StatusBadRequest, "Use an MP3, M4A, AAC, OGG or WAV file for the song.")

func (a *App) songStart(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return apiErr(c, err)
	}
	if a.media == nil {
		return apiErr(c, fiber.NewError(fiber.StatusServiceUnavailable, "Storage isn't configured."))
	}
	var in struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if err := c.BodyParser(&in); err != nil {
		return apiErr(c, fiber.NewError(fiber.StatusBadRequest, "invalid JSON: "+err.Error()))
	}
	if in.Size > mediaLimits["song"] {
		return apiErr(c, tooBig("song"))
	}
	ext := strings.ToLower(in.Name[strings.LastIndex(in.Name, ".")+1:])
	ct, ok := dropTypes[ext]
	if !ok {
		return apiErr(c, errSongType)
	}
	rnd := make([]byte, 6)
	rand.Read(rnd)
	path := songPrefix(f) + hex.EncodeToString(rnd) + "." + ext
	url, err := a.media.SignedUploadURL(path)
	if err != nil {
		return apiErr(c, err)
	}
	return c.JSON(fiber.Map{"url": url, "path": path, "type": ct})
}

func (a *App) songFinish(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return apiErr(c, err)
	}
	if a.media == nil {
		return apiErr(c, fiber.NewError(fiber.StatusServiceUnavailable, "Storage isn't configured."))
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := c.BodyParser(&in); err != nil {
		return apiErr(c, fiber.NewError(fiber.StatusBadRequest, "invalid JSON: "+err.Error()))
	}
	if !strings.HasPrefix(in.Path, songPrefix(f)) || strings.Contains(in.Path, "..") {
		return apiErr(c, fiber.NewError(fiber.StatusBadRequest, "That upload belongs to another letter."))
	}
	if in.Path == f.SongPath { // asked twice
		return c.JSON(fiber.Map{"ok": true})
	}
	head, size, err := a.media.Head(in.Path)
	if err != nil {
		return apiErr(c, err)
	}
	if size > mediaLimits["song"] {
		a.media.Delete(in.Path)
		return apiErr(c, tooBig("song"))
	}
	if sniffType("song", head, in.Path) == "" {
		a.media.Delete(in.Path)
		return apiErr(c, errSongType)
	}
	if err := a.store.SetMedia(f.ID, "song", in.Path); err != nil {
		a.media.Delete(in.Path)
		return apiErr(c, err)
	}
	a.media.Delete(f.SongPath)
	return c.JSON(fiber.Map{"ok": true, "at": time.Now().Unix()})
}

func songPrefix(f *Friend) string { return "songs/" + strconv.FormatInt(f.ID, 10) + "-" }
