package sugarcubes

import (
	"os"
	"path/filepath"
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
			SongTitle: "Late Drive Home", SongArtist: "Someone We Love", SongNote: "Every time this plays I think of our drive home.",
			PhotoNote: "that night at the beach"}
		if c.Query("photo") != "0" {
			fr.PhotoPath = "x"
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
			"Replies": []Reply{{Body: "Aww, thank you! I love you too.", CreatedAt: time.Now()}}})
	})
	f.Get("/dev/preview/home", func(c *fiber.Ctx) error {
		return a.render(c, "home", fiber.Map{"Title": "Sugar Cubes", "Error": c.Query("wrong") == "1"})
	})
	for _, kind := range MediaKinds {
		kind := kind
		f.Get("/dev/preview/"+kind, func(c *fiber.Ctx) error {
			for _, ext := range []string{".jpg", ".png", ".mp3", ".wav", ".m4a"} {
				p := filepath.Join(assets, kind+ext)
				if _, err := os.Stat(p); err == nil {
					return c.SendFile(p)
				}
			}
			return fiber.ErrNotFound
		})
	}
}
