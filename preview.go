package sugarcubes

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
)

// mountPreview adds /dev/preview pages with sample data, for designing without a database.
// Enabled only when DEV_PREVIEW is set; its value is a folder holding photo.jpg/.png and song.mp3/.wav.
func (a *App) mountPreview(f *fiber.App, assets string) {
	opened := time.Now()
	sample := func(c *fiber.Ctx) *Friend {
		fr := &Friend{ID: 1, Slug: "aysek", Name: "Aysek", Hint: "our favourite snack",
			CreatedAt: time.Now(), OpenedAt: &opened,
			Letter:    "Hi you.\n\nI’ve been meaning to write this for a long time. Thank you for every late-night call, every terrible joke, and every time you showed up without me having to ask.\n\nI hope we stay like this for a long, long time.",
			SongTitle: "Late Drive Home", SongArtist: "Someone", SongNote: "Every time this plays I think of our drive home.",
			PhotoNote: "that night at the beach"}
		// ?storm=1 shows the special edition.
		if c.Query("storm") == "1" {
			fr.Slug = "valen"
		}
		if c.Query("vibes") != "0" {
			fr.Vibes = map[string]string{}
			for _, v := range vibeKinds {
				fr.Vibes[v.Key] = v.Example
			}
			if c.Query("vibes") != "text" {
				fr.CharacterPath, fr.WeatherPath = "x", "x"
			}
		}
		// ?photos=N shows N frames in the strip (default 3).
		n, err := strconv.Atoi(c.Query("photos", "3"))
		if err != nil {
			n = 3
		}
		for i := 1; i <= n; i++ {
			fr.Photos = append(fr.Photos, Photo{ID: int64(i), Path: "x"})
		}
		if c.Query("cover") != "0" {
			fr.CoverPath = "x"
		}
		if c.Query("song") != "0" {
			fr.SongPath = "x"
		}
		return fr
	}
	f.Get("/dev/preview", func(c *fiber.Ctx) error {
		fr := sample(c)
		if c.Query("locked") == "1" {
			return a.render(c, "home", fiber.Map{"Title": "Sugar Cubes", "Error": c.Query("wrong") == "1"})
		}
		return a.render(c, "letter", fiber.Map{"Title": "For " + fr.Name, "Friend": fr, "Media": "/dev/preview",
			"Sent":    c.Query("sent") == "1",
			"Replies": []Reply{{Body: "Aww, thank you. This made my day.", CreatedAt: time.Now()}}})
	})
	f.Get("/dev/preview/home", func(c *fiber.Ctx) error {
		return a.render(c, "home", fiber.Map{"Title": "Sugar Cubes", "Error": c.Query("wrong") == "1"})
	})
	// Sample frames alternate between photo.* and cover.* so the strip looks varied.
	f.Get("/dev/preview/photo/:pid", func(c *fiber.Ctx) error {
		name := "photo"
		if id, _ := strconv.Atoi(c.Params("pid")); id%2 == 0 {
			name = "cover"
		}
		for _, ext := range []string{".jpg", ".png"} {
			if p := filepath.Join(assets, name+ext); fileExists(p) {
				return c.SendFile(p)
			}
		}
		return fiber.ErrNotFound
	})
	for _, kind := range append(MediaKinds, "photo") {
		kind := kind
		f.Get("/dev/preview/"+kind, func(c *fiber.Ctx) error {
			for _, ext := range []string{".jpg", ".png", ".mp3", ".wav", ".m4a"} {
				name := kind
				if kind == "character" {
					name = "photo"
				} else if kind == "weather" {
					name = "cover"
				}
				p := filepath.Join(assets, name+ext)
				if fileExists(p) {
					return c.SendFile(p)
				}
			}
			return fiber.ErrNotFound
		})
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
