package main

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type Friend struct {
	ID         int64
	Slug       string
	Name       string
	Hint       string
	Letter     string
	CreatedAt  time.Time
	OpenedAt   sql.NullTime
	ReplyCount int
	hash       string
}

type Reply struct {
	ID        int64
	FriendID  int64
	Friend    string
	Body      string
	CreatedAt time.Time
}

type Store struct{ db *sql.DB }

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
CREATE TABLE IF NOT EXISTS friends (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  hint TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL,
  letter TEXT NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  opened_at DATETIME
);
CREATE TABLE IF NOT EXISTS replies (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  friend_id INTEGER NOT NULL REFERENCES friends(id) ON DELETE CASCADE,
  body TEXT NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);`)
	return &Store{db}, err
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		s = "teman"
	}
	return s
}

const friendCols = `f.id, f.slug, f.name, f.hint, f.letter, f.created_at, f.opened_at, f.password_hash,
  (SELECT COUNT(*) FROM replies r WHERE r.friend_id = f.id)`

func scanFriend(row interface{ Scan(...any) error }) (*Friend, error) {
	f := &Friend{}
	err := row.Scan(&f.ID, &f.Slug, &f.Name, &f.Hint, &f.Letter, &f.CreatedAt, &f.OpenedAt, &f.hash, &f.ReplyCount)
	return f, err
}

func (s *Store) Friends() ([]*Friend, error) {
	rows, err := s.db.Query(`SELECT ` + friendCols + ` FROM friends f ORDER BY f.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Friend
	for rows.Next() {
		f, err := scanFriend(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) FriendBySlug(slug string) (*Friend, error) {
	return scanFriend(s.db.QueryRow(`SELECT `+friendCols+` FROM friends f WHERE f.slug = ?`, slug))
}

func (s *Store) FriendByID(id int64) (*Friend, error) {
	return scanFriend(s.db.QueryRow(`SELECT `+friendCols+` FROM friends f WHERE f.id = ?`, id))
}

func (f *Friend) CheckPassword(pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(f.hash), []byte(pw)) == nil
}

func (s *Store) CreateFriend(name, hint, password, letter string) (*Friend, error) {
	if strings.TrimSpace(name) == "" || password == "" {
		return nil, errors.New("nama dan password wajib diisi")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	base := slugify(name)
	slug := base
	for i := 2; ; i++ {
		var n int
		s.db.QueryRow(`SELECT COUNT(*) FROM friends WHERE slug = ?`, slug).Scan(&n)
		if n == 0 {
			break
		}
		slug = base + "-" + itoa(i)
	}
	res, err := s.db.Exec(`INSERT INTO friends (slug, name, hint, password_hash, letter) VALUES (?, ?, ?, ?, ?)`,
		slug, strings.TrimSpace(name), strings.TrimSpace(hint), string(h), letter)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.FriendByID(id)
}

func (s *Store) UpdateFriend(id int64, name, hint, password, letter string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("nama wajib diisi")
	}
	if _, err := s.db.Exec(`UPDATE friends SET name = ?, hint = ?, letter = ? WHERE id = ?`,
		strings.TrimSpace(name), strings.TrimSpace(hint), letter, id); err != nil {
		return err
	}
	if password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = s.db.Exec(`UPDATE friends SET password_hash = ? WHERE id = ?`, string(h), id)
		return err
	}
	return nil
}

func (s *Store) DeleteFriend(id int64) error {
	_, err := s.db.Exec(`DELETE FROM friends WHERE id = ?`, id)
	return err
}

func (s *Store) MarkOpened(id int64) {
	s.db.Exec(`UPDATE friends SET opened_at = CURRENT_TIMESTAMP WHERE id = ? AND opened_at IS NULL`, id)
}

func (s *Store) AddReply(friendID int64, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("balasannya masih kosong")
	}
	if len(body) > 10000 {
		return errors.New("balasannya kepanjangan (maks 10.000 karakter)")
	}
	_, err := s.db.Exec(`INSERT INTO replies (friend_id, body) VALUES (?, ?)`, friendID, body)
	return err
}

func (s *Store) Replies(friendID int64) ([]Reply, error) {
	q := `SELECT r.id, r.friend_id, f.name, r.body, r.created_at FROM replies r JOIN friends f ON f.id = r.friend_id`
	var rows *sql.Rows
	var err error
	if friendID > 0 {
		rows, err = s.db.Query(q+` WHERE r.friend_id = ? ORDER BY r.created_at DESC, r.id DESC`, friendID)
	} else {
		rows, err = s.db.Query(q + ` ORDER BY r.created_at DESC, r.id DESC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reply
	for rows.Next() {
		var r Reply
		if err := rows.Scan(&r.ID, &r.FriendID, &r.Friend, &r.Body, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
