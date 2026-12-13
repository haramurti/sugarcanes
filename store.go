package sugarcubes

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

type Friend struct {
	ID            int64             `json:"id"`
	Slug          string            `json:"slug"`
	Name          string            `json:"name"`
	Hint          string            `json:"hint"`
	Letter        string            `json:"letter"`
	CreatedAt     time.Time         `json:"created_at"`
	OpenedAt      *time.Time        `json:"opened_at"`
	ReplyCount    int               `json:"reply_count"`
	SongPath      string            `json:"song_path"`
	SongTitle     string            `json:"song_title"`
	SongArtist    string            `json:"song_artist"`
	SongNote      string            `json:"song_note"`
	PhotoNote     string            `json:"photo_note"`
	CoverPath     string            `json:"cover_path"`
	CharacterPath string            `json:"character_path"`
	WeatherPath   string            `json:"weather_path"`
	Code          string            `json:"code"` // readable copy of the password, for the admin
	Photos        []Photo           `json:"photos"`
	Vibes         map[string]string `json:"vibes"` // see vibes.go
	hash          string
}

// Photo is one frame of the letter's photo strip.
type Photo struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
}

// MediaKinds are the single files a letter can have: the song, its album cover,
// and a picture for each vibe answer. Photos are a list (see Photo).
var MediaKinds = []string{"song", "cover", "character", "weather"}

// MediaPath returns the storage path of the letter's song, cover or photo.
func (f *Friend) MediaPath(kind string) string {
	switch kind {
	case "song":
		return f.SongPath
	case "cover":
		return f.CoverPath
	case "character":
		return f.CharacterPath
	case "weather":
		return f.WeatherPath
	}
	return ""
}

// specialEditions are the letters that get the heavier snow and the sad blue dusk.
var specialEditions = map[string]bool{"nabila": true, "valen": true}

// Storm reports whether the letter page shows them.
func (f *Friend) Storm() bool { return specialEditions[f.Slug] }

type Reply struct {
	ID        int64     `json:"id"`
	FriendID  int64     `json:"friend_id"`
	Friend    string    `json:"friend"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct{ db *sql.DB }

func OpenStore(dsn string) (*Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(cfg.Host, ".pooler.supabase.com") {
		// Port 5432 is Supabase's session mode: 15 connections in total, each held
		// even while idle, so a burst of visitors locks everyone out. Port 6543
		// (transaction mode) lends a connection per query. It can't keep prepared
		// statements, hence the simple protocol.
		cfg.Port = 6543
		for _, fb := range cfg.Fallbacks {
			fb.Port = 6543
		}
		cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(10)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if os.Getenv("VERCEL") != "" {
		// Each serverless instance keeps its own pool; stay small so many
		// instances don't use up Supabase's pooler connections.
		db.SetMaxOpenConns(2)
		db.SetConnMaxIdleTime(30 * time.Second)
	}
	for try := 1; ; try++ {
		if err = db.Ping(); err == nil {
			break
		}
		if try == 4 {
			db.Close()
			return nil, err
		}
		time.Sleep(time.Duration(try) * 500 * time.Millisecond)
	}
	// The schema statements lock the tables, so run them only when they changed,
	// not every time a new instance starts.
	mark := fmt.Sprintf("%x", sha256.Sum256([]byte(schema)))
	var have string
	if db.QueryRow(`SELECT value FROM settings WHERE key = 'schema'`).Scan(&have); have == mark {
		return &Store{db}, nil
	}
	if _, err = db.Exec(schema); err == nil {
		_, err = db.Exec(`INSERT INTO settings (key, value) VALUES ('schema', $1)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, mark)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS friends (
  id BIGSERIAL PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  hint TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL,
  letter TEXT NOT NULL DEFAULT '',
  song_path TEXT NOT NULL DEFAULT '',
  song_title TEXT NOT NULL DEFAULT '',
  song_artist TEXT NOT NULL DEFAULT '',
  song_note TEXT NOT NULL DEFAULT '',
  photo_path TEXT NOT NULL DEFAULT '',
  photo_note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  opened_at TIMESTAMPTZ
);
ALTER TABLE friends ADD COLUMN IF NOT EXISTS cover_path TEXT NOT NULL DEFAULT '';
-- the code in plain text, so the admin can look it up
ALTER TABLE friends ADD COLUMN IF NOT EXISTS code TEXT NOT NULL DEFAULT '';
ALTER TABLE friends ADD COLUMN IF NOT EXISTS vibes JSONB NOT NULL DEFAULT '{}';
ALTER TABLE friends ADD COLUMN IF NOT EXISTS character_path TEXT NOT NULL DEFAULT '';
ALTER TABLE friends ADD COLUMN IF NOT EXISTS weather_path TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS replies (
  id BIGSERIAL PRIMARY KEY,
  friend_id BIGINT NOT NULL REFERENCES friends(id) ON DELETE CASCADE,
  body TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS replies_friend_idx ON replies(friend_id);
CREATE TABLE IF NOT EXISTS photos (
  id BIGSERIAL PRIMARY KEY,
  friend_id BIGINT NOT NULL REFERENCES friends(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS photos_friend_idx ON photos(friend_id);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
ALTER TABLE settings ENABLE ROW LEVEL SECURITY;
-- move single photos from before the photo strip into the photos table
INSERT INTO photos (friend_id, path) SELECT id, photo_path FROM friends WHERE photo_path <> '';
UPDATE friends SET photo_path = '' WHERE photo_path <> '';`

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		s = "friend"
	}
	return s
}

const friendCols = `f.id, f.slug, f.name, f.hint, f.letter, f.created_at, f.opened_at, f.password_hash,
  (SELECT COUNT(*) FROM replies r WHERE r.friend_id = f.id),
  f.song_path, f.song_title, f.song_artist, f.song_note, f.photo_note, f.cover_path, f.code, f.vibes, f.character_path, f.weather_path`

func scanFriend(row interface{ Scan(...any) error }) (*Friend, error) {
	f := &Friend{}
	var opened sql.NullTime
	var vibes []byte
	err := row.Scan(&f.ID, &f.Slug, &f.Name, &f.Hint, &f.Letter, &f.CreatedAt, &opened, &f.hash, &f.ReplyCount,
		&f.SongPath, &f.SongTitle, &f.SongArtist, &f.SongNote, &f.PhotoNote, &f.CoverPath, &f.Code, &vibes, &f.CharacterPath, &f.WeatherPath)
	if err == nil {
		err = json.Unmarshal(vibes, &f.Vibes)
	}
	if opened.Valid {
		f.OpenedAt = &opened.Time
	}
	return f, err
}

func (s *Store) Friends() ([]*Friend, error) {
	rows, err := s.db.Query(`SELECT ` + friendCols + ` FROM friends f ORDER BY lower(f.name)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Friend{}
	for rows.Next() {
		f, err := scanFriend(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, f := range out {
		if err := s.loadPhotos(f); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) loadPhotos(f *Friend) error {
	rows, err := s.db.Query(`SELECT id, path FROM photos WHERE friend_id = $1 ORDER BY id`, f.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	f.Photos = []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.Path); err != nil {
			return err
		}
		f.Photos = append(f.Photos, p)
	}
	return rows.Err()
}

func (s *Store) withPhotos(f *Friend, err error) (*Friend, error) {
	if err != nil {
		return f, err
	}
	return f, s.loadPhotos(f)
}

// AddPhoto appends a photo to the letter's strip.
func (s *Store) AddPhoto(friendID int64, path string) error {
	_, err := s.db.Exec(`INSERT INTO photos (friend_id, path) VALUES ($1, $2)`, friendID, path)
	return err
}

// DeletePhoto removes one photo of a letter and returns its storage path.
func (s *Store) DeletePhoto(friendID, photoID int64) (string, error) {
	var path string
	err := s.db.QueryRow(`DELETE FROM photos WHERE id = $1 AND friend_id = $2 RETURNING path`, photoID, friendID).Scan(&path)
	return path, err
}

func (s *Store) FriendBySlug(slug string) (*Friend, error) {
	return s.withPhotos(scanFriend(s.db.QueryRow(`SELECT `+friendCols+` FROM friends f WHERE f.slug = $1`, slug)))
}

func (s *Store) FriendByID(id int64) (*Friend, error) {
	return s.withPhotos(scanFriend(s.db.QueryRow(`SELECT `+friendCols+` FROM friends f WHERE f.id = $1`, id)))
}

// FriendByPassword finds the letter whose code matches pw (codes are unique).
func (s *Store) FriendByPassword(pw string) (*Friend, error) {
	id, err := s.matchPassword(pw, 0)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, sql.ErrNoRows
	}
	return s.FriendByID(id)
}

// RememberCode fills in the readable code of a letter made before codes were
// kept, once someone has typed the right one.
func (s *Store) RememberCode(id int64, code string) error {
	_, err := s.db.Exec(`UPDATE friends SET code = $1 WHERE id = $2 AND code = ''`, code, id)
	return err
}

// matchPassword returns the id of a letter (other than except) whose code is pw, or 0.
func (s *Store) matchPassword(pw string, except int64) (int64, error) {
	if pw == "" {
		return 0, nil
	}
	var found int64
	err := s.db.QueryRow(`SELECT id FROM friends WHERE code = $1 AND id <> $2`, pw, except).Scan(&found)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return found, err
	}
	// Letters from before codes were kept as text only have a hash.
	rows, err := s.db.Query(`SELECT id, password_hash FROM friends WHERE password_hash <> '' AND id <> $1`, except)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h string
		if err := rows.Scan(&id, &h); err != nil {
			return 0, err
		}
		if bcrypt.CompareHashAndPassword([]byte(h), []byte(pw)) == nil {
			return id, nil
		}
	}
	return 0, rows.Err()
}

// ErrCodeTaken means another letter already uses this code.
var ErrCodeTaken = errors.New("another letter already uses this password, pick a different one")

func (f *Friend) CheckPassword(pw string) bool {
	if f.Code != "" {
		return f.Code == pw
	}
	return bcrypt.CompareHashAndPassword([]byte(f.hash), []byte(pw)) == nil
}

// FriendInput is what the admin can set on a letter. Nil fields are left unchanged on update.
type FriendInput struct {
	Name       *string           `json:"name"`
	Hint       *string           `json:"hint"`
	Password   *string           `json:"password"`
	Letter     *string           `json:"letter"`
	SongTitle  *string           `json:"song_title"`
	SongArtist *string           `json:"song_artist"`
	SongNote   *string           `json:"song_note"`
	PhotoNote  *string           `json:"photo_note"`
	Vibes      map[string]string `json:"vibes"` // only the given keys change
}

func (s *Store) CreateFriend(in FriendInput) (*Friend, error) {
	in.trimPassword()
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" || in.Password == nil || *in.Password == "" {
		return nil, errors.New("name and password are required")
	}
	if id, err := s.matchPassword(*in.Password, 0); err != nil {
		return nil, err
	} else if id != 0 {
		return nil, ErrCodeTaken
	}
	base := slugify(*in.Name)
	slug := base
	for i := 2; ; i++ {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM friends WHERE slug = $1`, slug).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
		slug = base + "-" + itoa(i)
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO friends (slug, name, password_hash, code) VALUES ($1, $2, '', $3) RETURNING id`,
		slug, strings.TrimSpace(*in.Name), *in.Password).Scan(&id)
	if err != nil {
		return nil, err
	}
	in.Name, in.Password = nil, nil
	if err := s.UpdateFriend(id, in); err != nil {
		return nil, err
	}
	return s.FriendByID(id)
}

// trimPassword drops stray spaces, which the code form also ignores.
func (in *FriendInput) trimPassword() {
	if in.Password != nil {
		p := strings.TrimSpace(*in.Password)
		in.Password = &p
	}
}

func (s *Store) UpdateFriend(id int64, in FriendInput) error {
	in.trimPassword()
	sets := []string{}
	args := []any{}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	trim := func(p *string) string { return strings.TrimSpace(*p) }
	if in.Name != nil {
		if trim(in.Name) == "" {
			return errors.New("name can't be empty")
		}
		add("name", trim(in.Name))
	}
	if in.Password != nil && *in.Password != "" {
		if other, err := s.matchPassword(*in.Password, id); err != nil {
			return err
		} else if other != 0 {
			return ErrCodeTaken
		}
		add("password_hash", "")
		add("code", *in.Password)
	}
	if in.Hint != nil {
		add("hint", trim(in.Hint))
	}
	if in.Letter != nil {
		add("letter", *in.Letter)
	}
	if in.SongTitle != nil {
		add("song_title", trim(in.SongTitle))
	}
	if in.SongArtist != nil {
		add("song_artist", trim(in.SongArtist))
	}
	if in.SongNote != nil {
		add("song_note", trim(in.SongNote))
	}
	if in.PhotoNote != nil {
		add("photo_note", trim(in.PhotoNote))
	}
	if v := cleanVibes(in.Vibes); len(v) > 0 {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		args = append(args, string(b))
		sets = append(sets, "vibes = vibes || $"+itoa(len(args))+"::jsonb")
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, id)
	_, err := s.db.Exec(`UPDATE friends SET `+strings.Join(sets, ", ")+` WHERE id = $`+itoa(len(args)), args...)
	return err
}

// SetMedia stores the object-storage path of a letter's song, cover or photo ("" clears it).
func (s *Store) SetMedia(id int64, kind, path string) error {
	col := map[string]string{"song": "song_path", "photo": "photo_path", "cover": "cover_path", "character": "character_path", "weather": "weather_path"}[kind]
	if col == "" {
		return errors.New("unknown media kind")
	}
	_, err := s.db.Exec(`UPDATE friends SET `+col+` = $1 WHERE id = $2`, path, id)
	return err
}

func (s *Store) DeleteFriend(id int64) error {
	_, err := s.db.Exec(`DELETE FROM friends WHERE id = $1`, id)
	return err
}

func (s *Store) MarkOpened(id int64) {
	s.db.Exec(`UPDATE friends SET opened_at = now() WHERE id = $1 AND opened_at IS NULL`, id)
}

func (s *Store) AddReply(friendID int64, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("your reply is empty")
	}
	if len(body) > 10000 {
		return errors.New("your reply is too long (max 10,000 characters)")
	}
	_, err := s.db.Exec(`INSERT INTO replies (friend_id, body) VALUES ($1, $2)`, friendID, body)
	return err
}

func (s *Store) Replies(friendID int64) ([]Reply, error) {
	q := `SELECT r.id, r.friend_id, f.name, r.body, r.created_at FROM replies r JOIN friends f ON f.id = r.friend_id`
	var rows *sql.Rows
	var err error
	if friendID > 0 {
		rows, err = s.db.Query(q+` WHERE r.friend_id = $1 ORDER BY r.created_at DESC, r.id DESC`, friendID)
	} else {
		rows, err = s.db.Query(q + ` ORDER BY r.created_at DESC, r.id DESC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Reply{}
	for rows.Next() {
		var r Reply
		if err := rows.Scan(&r.ID, &r.FriendID, &r.Friend, &r.Body, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
