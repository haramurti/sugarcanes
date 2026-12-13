package sugarcubes

import (
	"database/sql"
	"errors"
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Maintenance hides the letters behind a "be right back" page. The switch is
// in the database, so it works at once, locally and on Vercel, without a deploy.

func (s *Store) Maintenance() (bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'maintenance'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "on", err
}

func (s *Store) SetMaintenance(on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES ('maintenance', $1)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, v)
	return err
}

// maintenanceGate shows friends the maintenance page. The admin still sees everything.
func (a *App) maintenanceGate(c *fiber.Ctx) error {
	for _, p := range []string{"/admin", "/api/admin", "/static", "/dev/preview"} {
		if c.Path() == p || strings.HasPrefix(c.Path(), p+"/") {
			return c.Next()
		}
	}
	if a.isAdmin(c) {
		return c.Next()
	}
	on, err := a.store.Maintenance()
	if err != nil {
		log.Println("maintenance:", err)
		return c.Next()
	}
	if !on {
		return c.Next()
	}
	c.Set("Cache-Control", "no-store")
	c.Status(fiber.StatusServiceUnavailable)
	return a.render(c, "maintenance", fiber.Map{"Title": "Sugar Cubes"})
}

func (a *App) adminMaintenance(c *fiber.Ctx) error {
	if err := a.store.SetMaintenance(c.FormValue("on") == "1"); err != nil {
		return err
	}
	return c.Redirect("/admin", fiber.StatusSeeOther)
}
