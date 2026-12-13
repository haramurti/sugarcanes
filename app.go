package sugarcubes

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // timezone data even where the OS has none

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

//go:embed web
var webFS embed.FS

type App struct {
	store      *Store
	media      *Storage
	apiToken   string
	tpl        map[string]*template.Template
	secret     []byte
	adminPass  string
	senderName string
	secure     bool
}

// bootVersion changes with every deploy so browsers refetch CSS/JS.
// On Vercel it's the commit; locally it changes on every start.
var bootVersion = func() string {
	if sha := os.Getenv("VERCEL_GIT_COMMIT_SHA"); len(sha) >= 8 {
		return sha[:8]
	}
	return strconv.FormatInt(time.Now().Unix(), 36)
}()

func itoa(i int) string { return strconv.Itoa(i) }

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// New builds the whole web app from environment variables. The local server
// (cmd/server) and the Vercel function (api/index.go) both call it.
func New() (*fiber.App, error) {
	// Vercel reserves TZ, so the timezone for letter dates comes from APP_TZ.
	if tz := os.Getenv("APP_TZ"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			time.Local = loc
		} else {
			log.Println("⚠️  APP_TZ:", err)
		}
	}
	preview := os.Getenv("DEV_PREVIEW") != ""
	dsn := os.Getenv("DATABASE_URL")
	var store *Store
	var err error
	switch {
	case dsn != "":
		if store, err = OpenStore(dsn); err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
	case preview:
		log.Println("⚠️  no DATABASE_URL: only /dev/preview works")
	default:
		return nil, errors.New("DATABASE_URL is required (Postgres / Supabase connection string)")
	}
	media := NewStorage(os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_SERVICE_KEY"), env("SUPABASE_BUCKET", "sugarcubes"))
	if media == nil {
		log.Println("⚠️  SUPABASE_URL / SUPABASE_SERVICE_KEY not set: song and photo uploads are off")
	}

	secret := []byte(os.Getenv("SESSION_SECRET"))
	if len(secret) == 0 {
		secret = make([]byte, 32)
		rand.Read(secret)
		log.Println("⚠️  SESSION_SECRET not set: sessions reset on every restart")
	}
	adminPass := os.Getenv("ADMIN_PASSWORD")
	if adminPass == "" {
		log.Println("⚠️  ADMIN_PASSWORD not set: /admin is locked")
	}

	app := &App{
		store:      store,
		media:      media,
		apiToken:   os.Getenv("ADMIN_API_TOKEN"),
		secret:     secret,
		adminPass:  adminPass,
		senderName: env("SENDER_NAME", "N"),
		secure:     os.Getenv("COOKIE_SECURE") == "true",
	}
	app.loadTemplates()

	f := fiber.New(fiber.Config{
		ErrorHandler: app.errorHandler,
		BodyLimit:    120 * 1024 * 1024,         // room for a song plus several photos
		ProxyHeader:  os.Getenv("PROXY_HEADER"), // e.g. "Fly-Client-IP" or "X-Forwarded-For"
	})
	f.Use(recover.New(), logger.New())
	f.Use(func(c *fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Referrer-Policy", "same-origin")
		return c.Next()
	})

	static, _ := fs.Sub(webFS, "web/static")
	f.Use("/static", filesystem.New(filesystem.Config{Root: http.FS(static), MaxAge: 3600}))

	// Counted per IP *and* route, so replying doesn't eat into password attempts.
	slow := limiter.New(limiter.Config{Max: 10, Expiration: time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string { return c.IP() + " " + c.Route().Path },
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Slow down a little. Try again in a minute.")
		}})

	if store == nil { // preview-only mode: everything except /dev/preview needs a database
		f.Use(func(c *fiber.Ctx) error {
			if strings.HasPrefix(c.Path(), "/dev/preview") || strings.HasPrefix(c.Path(), "/static") {
				return c.Next()
			}
			return fiber.NewError(fiber.StatusServiceUnavailable, "No database connected. Set DATABASE_URL, or open /dev/preview.")
		})
	}

	if store != nil {
		f.Use(app.maintenanceGate)
	}

	f.Get("/", app.home)
	f.Get("/f/:slug", app.letter)
	f.Post("/unlock", slow, app.unlock)
	f.Post("/f/:slug/reply", slow, app.reply)
	f.Post("/f/:slug/lock", app.lock)
	f.Get("/f/:slug/song", app.mediaFile("song"))
	f.Get("/f/:slug/cover", app.mediaFile("cover"))
	f.Get("/f/:slug/character", app.mediaFile("character"))
	f.Get("/f/:slug/weather", app.mediaFile("weather"))
	f.Get("/f/:slug/photo", app.photoFile)
	f.Get("/f/:slug/photo/:pid", app.photoFile)

	f.Get("/admin", app.admin)
	f.Post("/admin/login", slow, app.adminLogin)
	f.Post("/admin/logout", app.adminLogout)
	f.Post("/admin/friends", app.requireAdmin, app.adminCreate)
	f.Post("/admin/maintenance", app.requireAdmin, app.adminMaintenance)
	f.Get("/admin/friends/:id", app.requireAdmin, app.adminEdit)
	f.Post("/admin/friends/:id", app.requireAdmin, app.adminUpdate)
	f.Post("/admin/friends/:id/song/start", app.requireAdmin, app.songStart)
	f.Post("/admin/friends/:id/song/finish", app.requireAdmin, app.songFinish)
	f.Post("/admin/friends/:id/delete", app.requireAdmin, app.adminDelete)

	app.mountAPI(f.Group("/api/admin", app.requireAPI))
	if preview {
		app.mountPreview(f, os.Getenv("DEV_PREVIEW"))
	}

	return f, nil
}

// ---------- templates ----------

func (a *App) loadTemplates() {
	funcs := template.FuncMap{
		"paras": func(s string) []string {
			s = strings.ReplaceAll(s, "\r\n", "\n")
			var out []string
			for _, p := range strings.Split(s, "\n\n") {
				if p = strings.TrimSpace(p); p != "" {
					out = append(out, p)
				}
			}
			return out
		},
		"initial": func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) == 0 {
				return "?"
			}
			return strings.ToUpper(string(r[0]))
		},
		"hue": func(s string) int {
			h := 0
			for _, r := range s {
				h = (h*31 + int(r)) % 360
			}
			return h
		},
		"vibeFields": vibeFields,
		"date": func(t time.Time) string {
			months := []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
			return months[t.Month()-1] + " " + strconv.Itoa(t.Day()) + ", " + strconv.Itoa(t.Year())
		},
		"sender":  func() string { return a.senderName },
		"seq":     func(n int) []struct{} { return make([]struct{}, n) },
		"version": func() string { return bootVersion },
	}
	a.tpl = map[string]*template.Template{}
	for _, name := range []string{"home", "letter", "admin", "edit", "error", "maintenance"} {
		a.tpl[name] = template.Must(template.New("").Funcs(funcs).ParseFS(webFS, "web/templates/layout.html", "web/templates/flowers.html", "web/templates/vibes.html", "web/templates/"+name+".html"))
	}
}

func (a *App) render(c *fiber.Ctx, name string, data fiber.Map) error {
	c.Type("html", "utf-8")
	return a.tpl[name].ExecuteTemplate(c.Response().BodyWriter(), "layout", data)
}

func (a *App) errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	msg := "Something went wrong. Please try again in a moment."
	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
		msg = e.Message
		if code == fiber.StatusNotFound {
			msg = "This page doesn’t exist."
		}
	} else {
		log.Println("error:", err)
	}
	c.Status(code)
	return a.render(c, "error", fiber.Map{"Title": "Oops", "Message": msg})
}

// ---------- signed cookies ----------

func (a *App) sign(v string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(v))
	return v + "." + hex.EncodeToString(m.Sum(nil))
}

func (a *App) verify(s string) (string, bool) {
	i := strings.LastIndex(s, ".")
	if i < 0 {
		return "", false
	}
	v := s[:i]
	if !hmac.Equal([]byte(a.sign(v)), []byte(s)) {
		return "", false
	}
	parts := strings.Split(v, "|")
	exp, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	return strings.Join(parts[:len(parts)-1], "|"), true
}

func (a *App) setSession(c *fiber.Ctx, name, value string, ttl time.Duration) {
	exp := time.Now().Add(ttl)
	c.Cookie(&fiber.Cookie{
		Name: name, Value: a.sign(value + "|" + strconv.FormatInt(exp.Unix(), 10)),
		Expires: exp, HTTPOnly: true, Secure: a.secure, SameSite: "Lax", Path: "/",
	})
}

func (a *App) clearSession(c *fiber.Ctx, name string) {
	c.Cookie(&fiber.Cookie{Name: name, Value: "", Expires: time.Unix(0, 0), HTTPOnly: true, Path: "/"})
}

func friendCookie(id int64) string { return "sc_f" + strconv.FormatInt(id, 10) }

func (a *App) unlocked(c *fiber.Ctx, f *Friend) bool {
	v, ok := a.verify(c.Cookies(friendCookie(f.ID)))
	return ok && v == strconv.FormatInt(f.ID, 10)
}

func (a *App) isAdmin(c *fiber.Ctx) bool {
	v, ok := a.verify(c.Cookies("sc_admin"))
	return ok && v == "admin"
}

func (a *App) requireAdmin(c *fiber.Ctx) error {
	if !a.isAdmin(c) {
		return c.Redirect("/admin")
	}
	return c.Next()
}

// ---------- friend pages ----------

func (a *App) home(c *fiber.Ctx) error {
	return a.render(c, "home", fiber.Map{"Title": "Sugar Cubes", "Error": c.Query("wrong") == "1"})
}

func (a *App) friend(c *fiber.Ctx) (*Friend, error) {
	f, err := a.store.FriendBySlug(c.Params("slug"))
	if err != nil {
		return nil, fiber.ErrNotFound
	}
	return f, nil
}

// toHome sends anyone without access back to the code screen. Unknown and
// locked letters look the same, so nobody can find out who has a letter.
func toHome(c *fiber.Ctx) error { return c.Redirect("/", fiber.StatusSeeOther) }

func (a *App) letter(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil || !a.unlocked(c, f) {
		return toHome(c)
	}
	data := fiber.Map{"Title": "For " + f.Name, "Friend": f, "Media": "/f/" + f.Slug, "Sent": c.Query("sent") == "1"}
	replies, err := a.store.Replies(f.ID)
	if err != nil {
		return err
	}
	data["Replies"] = replies
	return a.render(c, "letter", data)
}

func (a *App) unlock(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.FormValue("password"))
	f, err := a.store.FriendByPassword(code)
	if err != nil {
		return c.Redirect("/?wrong=1", fiber.StatusSeeOther)
	}
	if f.Code == "" {
		if err := a.store.RememberCode(f.ID, code); err != nil {
			log.Println("remember code:", err)
		}
	}
	a.store.MarkOpened(f.ID)
	a.setSession(c, friendCookie(f.ID), strconv.FormatInt(f.ID, 10), 30*24*time.Hour)
	return c.Redirect("/f/"+f.Slug, fiber.StatusSeeOther)
}

func (a *App) lock(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return toHome(c)
	}
	a.clearSession(c, friendCookie(f.ID))
	return c.Redirect("/", fiber.StatusSeeOther)
}

func (a *App) reply(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return err
	}
	if !a.unlocked(c, f) {
		return toHome(c)
	}
	if err := a.store.AddReply(f.ID, c.FormValue("body")); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.Redirect("/f/"+f.Slug+"?sent=1#balasan", fiber.StatusSeeOther)
}

// loadDotEnv reads KEY=VALUE lines from a local .env file. Variables already
// set in the environment win, so production config is never overridden.
func LoadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if i := strings.Index(v, " #"); i >= 0 {
			v = v[:i]
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}
