package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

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
	tpl        map[string]*template.Template
	secret     []byte
	adminPass  string
	senderName string
	secure     bool
}

func itoa(i int) string { return strconv.Itoa(i) }

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	store, err := OpenStore(env("DB_PATH", "sugarcubes.db"))
	if err != nil {
		log.Fatal(err)
	}

	secret := []byte(os.Getenv("SESSION_SECRET"))
	if len(secret) == 0 {
		secret = make([]byte, 32)
		rand.Read(secret)
		log.Println("⚠️  SESSION_SECRET belum di-set: sesi akan reset tiap restart")
	}
	adminPass := os.Getenv("ADMIN_PASSWORD")
	if adminPass == "" {
		log.Println("⚠️  ADMIN_PASSWORD belum di-set: halaman /admin dikunci")
	}

	app := &App{
		store:      store,
		secret:     secret,
		adminPass:  adminPass,
		senderName: env("SENDER_NAME", "aku"),
		secure:     os.Getenv("COOKIE_SECURE") == "true",
	}
	app.loadTemplates()

	f := fiber.New(fiber.Config{
		ErrorHandler: app.errorHandler,
		BodyLimit:    256 * 1024,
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

	slow := limiter.New(limiter.Config{Max: 8, Expiration: time.Minute,
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Pelan-pelan dulu ya. Coba lagi semenit lagi.")
		}})

	f.Get("/", app.home)
	f.Get("/f/:slug", app.letter)
	f.Post("/f/:slug/unlock", slow, app.unlock)
	f.Post("/f/:slug/reply", slow, app.reply)
	f.Post("/f/:slug/lock", app.lock)

	f.Get("/admin", app.admin)
	f.Post("/admin/login", slow, app.adminLogin)
	f.Post("/admin/logout", app.adminLogout)
	f.Post("/admin/friends", app.requireAdmin, app.adminCreate)
	f.Get("/admin/friends/:id", app.requireAdmin, app.adminEdit)
	f.Post("/admin/friends/:id", app.requireAdmin, app.adminUpdate)
	f.Post("/admin/friends/:id/delete", app.requireAdmin, app.adminDelete)

	addr := ":" + env("PORT", "3000")
	log.Println("sugarcubes jalan di", addr)
	log.Fatal(f.Listen(addr))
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
		"date": func(t time.Time) string {
			months := []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
			return strconv.Itoa(t.Day()) + " " + months[t.Month()-1] + " " + strconv.Itoa(t.Year())
		},
		"sender": func() string { return a.senderName },
	}
	a.tpl = map[string]*template.Template{}
	for _, name := range []string{"home", "letter", "admin", "edit", "error"} {
		a.tpl[name] = template.Must(template.New("").Funcs(funcs).ParseFS(webFS, "web/templates/layout.html", "web/templates/"+name+".html"))
	}
}

func (a *App) render(c *fiber.Ctx, name string, data fiber.Map) error {
	c.Type("html", "utf-8")
	return a.tpl[name].ExecuteTemplate(c.Response().BodyWriter(), "layout", data)
}

func (a *App) errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	msg := "Ada yang salah di server. Coba lagi sebentar ya."
	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
		msg = e.Message
		if code == fiber.StatusNotFound {
			msg = "Halaman ini nggak ada."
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
	friends, err := a.store.Friends()
	if err != nil {
		return err
	}
	return a.render(c, "home", fiber.Map{"Title": "Sugar Cubes", "Friends": friends})
}

func (a *App) friend(c *fiber.Ctx) (*Friend, error) {
	f, err := a.store.FriendBySlug(c.Params("slug"))
	if err != nil {
		return nil, fiber.ErrNotFound
	}
	return f, nil
}

func (a *App) letter(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return err
	}
	data := fiber.Map{"Title": "Untuk " + f.Name, "Friend": f, "Sent": c.Query("terkirim") == "1"}
	if !a.unlocked(c, f) {
		data["Locked"] = true
		data["Error"] = c.Query("salah") == "1"
		return a.render(c, "letter", data)
	}
	replies, err := a.store.Replies(f.ID)
	if err != nil {
		return err
	}
	data["Replies"] = replies
	return a.render(c, "letter", data)
}

func (a *App) unlock(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return err
	}
	if !f.CheckPassword(c.FormValue("password")) {
		return c.Redirect("/f/"+f.Slug+"?salah=1", fiber.StatusSeeOther)
	}
	a.store.MarkOpened(f.ID)
	a.setSession(c, friendCookie(f.ID), strconv.FormatInt(f.ID, 10), 30*24*time.Hour)
	return c.Redirect("/f/"+f.Slug, fiber.StatusSeeOther)
}

func (a *App) lock(c *fiber.Ctx) error {
	f, err := a.friend(c)
	if err != nil {
		return err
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
		return c.Redirect("/f/"+f.Slug, fiber.StatusSeeOther)
	}
	if err := a.store.AddReply(f.ID, c.FormValue("body")); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.Redirect("/f/"+f.Slug+"?terkirim=1#balasan", fiber.StatusSeeOther)
}

// ---------- admin ----------

func (a *App) admin(c *fiber.Ctx) error {
	if !a.isAdmin(c) {
		return a.render(c, "admin", fiber.Map{"Title": "Admin", "Login": true,
			"Error": c.Query("salah") == "1", "Disabled": a.adminPass == ""})
	}
	friends, err := a.store.Friends()
	if err != nil {
		return err
	}
	replies, err := a.store.Replies(0)
	if err != nil {
		return err
	}
	return a.render(c, "admin", fiber.Map{"Title": "Admin", "Friends": friends, "Replies": replies, "Notice": c.Query("ok")})
}

func (a *App) adminLogin(c *fiber.Ctx) error {
	pw := c.FormValue("password")
	if a.adminPass == "" || subtle.ConstantTimeCompare([]byte(pw), []byte(a.adminPass)) != 1 {
		return c.Redirect("/admin?salah=1", fiber.StatusSeeOther)
	}
	a.setSession(c, "sc_admin", "admin", 7*24*time.Hour)
	return c.Redirect("/admin", fiber.StatusSeeOther)
}

func (a *App) adminLogout(c *fiber.Ctx) error {
	a.clearSession(c, "sc_admin")
	return c.Redirect("/admin", fiber.StatusSeeOther)
}

func (a *App) adminCreate(c *fiber.Ctx) error {
	_, err := a.store.CreateFriend(c.FormValue("name"), c.FormValue("hint"), c.FormValue("password"), c.FormValue("letter"))
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.Redirect("/admin?ok=dibuat", fiber.StatusSeeOther)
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
	return a.render(c, "edit", fiber.Map{"Title": "Edit " + f.Name, "Friend": f, "Replies": replies})
}

func (a *App) adminUpdate(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return err
	}
	if err := a.store.UpdateFriend(f.ID, c.FormValue("name"), c.FormValue("hint"), c.FormValue("password"), c.FormValue("letter")); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.Redirect("/admin?ok=disimpan", fiber.StatusSeeOther)
}

func (a *App) adminDelete(c *fiber.Ctx) error {
	f, err := a.adminFriend(c)
	if err != nil {
		return err
	}
	if err := a.store.DeleteFriend(f.ID); err != nil {
		return err
	}
	return c.Redirect("/admin?ok=dihapus", fiber.StatusSeeOther)
}
