package sugarcubes

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ImportFolder creates or updates one letter per sub-folder of dir:
//
//	letters/
//	  Rara/
//	    letter.txt   the letter (blank line between paragraphs)
//	    info.txt     code: …, song_title: …, song_artist: …, song_note: …, photo_note: …,
//	                 character: …, weather: … (pictures: character.jpg, weather.jpg)
//	    song.mp3     any .mp3 .m4a .aac .ogg .wav (one per folder)
//	    *.jpg        every other image becomes a frame of the photo strip,
//	                 in filename order (1.jpg, 2.jpg, …)
//	    cover.jpg    album cover for the song (optional)
//
// The folder name is the friend's name. Folders starting with "_" or "." are
// skipped. Songs and photos are only uploaded again when the file changed
// (tracked in a hidden .uploaded file inside each folder).
func ImportFolder(dir string, dryRun, fetch bool, log func(string, ...any)) error {
	store, err := OpenStore(os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	media := NewStorage(os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_SERVICE_KEY"), env("SUPABASE_BUCKET", "sugarcubes"))
	if media == nil {
		return errors.New("SUPABASE_URL / SUPABASE_SERVICE_KEY not set")
	}
	a := &App{store: store, media: media}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failed []string
	// Loose songs named "Title - Artist - Recipient.mp3" sit right in dir;
	// an image with the same kind of name is that song's album cover.
	loose := map[string]*looseSong{}
	var looseCovers []os.DirEntry
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.IsDir() && photoExts[ext] && !strings.HasPrefix(e.Name(), ".") {
			looseCovers = append(looseCovers, e)
		}
		if e.IsDir() || !songExts[ext] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), " - ")
		if len(parts) != 3 {
			log(`  ✗ %s: name it "Title - Artist - Recipient%s"`, e.Name(), ext)
			failed = append(failed, e.Name())
			continue
		}
		ls := &looseSong{path: filepath.Join(dir, e.Name()), title: strings.TrimSpace(parts[0]),
			artist: strings.TrimSpace(parts[1]), to: strings.TrimSpace(parts[2])}
		key := slugify(ls.to)
		if prev, ok := loose[key]; ok {
			log("  ✗ two songs for %s: %s, %s", ls.to, filepath.Base(prev.path), e.Name())
			failed = append(failed, e.Name())
			delete(loose, key)
			continue
		}
		loose[key] = ls
	}
	for _, e := range looseCovers {
		parts := strings.Split(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), " - ")
		if len(parts) != 3 {
			continue
		}
		to := strings.TrimSpace(parts[2])
		ls := loose[slugify(to)]
		if ls == nil {
			ls = &looseSong{to: to}
			loose[slugify(to)] = ls
		}
		ls.cover = filepath.Join(dir, e.Name())
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ls := loose[slugify(e.Name())]
		delete(loose, slugify(e.Name()))
		if err := a.importOne(dir, filepath.Join(dir, e.Name()), e.Name(), ls, dryRun, fetch, log); err != nil {
			log("  ✗ %s: %v", e.Name(), err)
			failed = append(failed, e.Name())
		}
	}
	// Loose songs for letters that have no folder (written in /admin).
	for _, ls := range loose {
		if err := a.importOne(dir, "", ls.to, ls, dryRun, fetch, log); err != nil {
			log("  ✗ %s: %v", ls.to, err)
			failed = append(failed, ls.to)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d item(s) failed: %s", len(failed), strings.Join(failed, ", "))
	}
	return nil
}

var songExts = map[string]bool{".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".wav": true}
var photoExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true}

type looseSong struct{ path, title, artist, to, cover string }

// importOne imports one friend. dir is their folder ("" when only a loose song
// names them); root is the letters folder.
func (a *App) importOne(root, dir, name string, ls *looseSong, dryRun, fetch bool, log func(string, ...any)) error {
	var files []os.DirEntry
	if dir != "" {
		var err error
		if files, err = os.ReadDir(dir); err != nil {
			return err
		}
	}
	var song, cover, character, weather string
	var photos []string
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name()))
		switch {
		case f.IsDir() || strings.HasPrefix(f.Name(), "."):
		case songExts[ext]:
			if song != "" {
				return fmt.Errorf("more than one song file (%s, %s)", filepath.Base(song), f.Name())
			}
			song = filepath.Join(dir, f.Name())
		case photoExts[ext] && isCoverName(f.Name()):
			cover = filepath.Join(dir, f.Name())
		case photoExts[ext] && strings.EqualFold(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())), "character"):
			character = filepath.Join(dir, f.Name())
		case photoExts[ext] && strings.EqualFold(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())), "weather"):
			weather = filepath.Join(dir, f.Name())
		case photoExts[ext]:
			photos = append(photos, filepath.Join(dir, f.Name()))
		}
	}

	if ls != nil && ls.path != "" {
		if song != "" {
			return fmt.Errorf("has a song in its folder and %q", filepath.Base(ls.path))
		}
		song = ls.path
	}
	if ls != nil && ls.cover != "" && cover == "" {
		cover = ls.cover
	}
	info := map[string]string{}
	if dir != "" {
		var err error
		if info, err = readInfo(filepath.Join(dir, "info.txt")); err != nil {
			return err
		}
	}
	in := FriendInput{Name: &name}
	if dir == "" {
		// no folder: nothing to read
	} else if b, err := os.ReadFile(filepath.Join(dir, "letter.txt")); err == nil {
		s := strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
		in.Letter = &s
	} else if !os.IsNotExist(err) {
		return err
	}
	if v, ok := info["code"]; ok {
		in.Password = &v
	}
	for key, dst := range map[string]**string{"song_title": &in.SongTitle, "song_artist": &in.SongArtist, "song_note": &in.SongNote, "photo_note": &in.PhotoNote} {
		if v, ok := info[key]; ok {
			*dst = &v
		}
	}
	in.Vibes = pickVibes(func(key string) (string, bool) { v, ok := info[key]; return v, ok })
	if ls != nil && ls.path != "" {
		if in.SongTitle == nil {
			in.SongTitle = &ls.title
		}
		if in.SongArtist == nil {
			in.SongArtist = &ls.artist
		}
	}
	// "Artist - Title.mp3" fills in what info.txt left out.
	if song != "" && (in.SongTitle == nil || in.SongArtist == nil) {
		base := strings.TrimSuffix(filepath.Base(song), filepath.Ext(song))
		if artist, title, ok := strings.Cut(base, " - "); ok {
			artist, title = strings.TrimSpace(artist), strings.TrimSpace(title)
			if in.SongArtist == nil {
				in.SongArtist = &artist
			}
			if in.SongTitle == nil {
				in.SongTitle = &title
			}
		}
	}

	existing, err := a.store.FriendBySlug(slugify(name))
	if errors.Is(err, sql.ErrNoRows) {
		existing = nil
	} else if err != nil {
		return err
	}
	verb := "update"
	if existing == nil && dir == "" {
		return fmt.Errorf("no letter for %q yet: make a folder letters/%s or write it in /admin first", name, name)
	}
	if existing == nil {
		verb = "create"
		if in.Password == nil || *in.Password == "" {
			return errors.New(`new letter needs "code: …" in info.txt`)
		}
		if in.Letter == nil {
			return errors.New("new letter needs a letter.txt")
		}
	}

	marksPath := filepath.Join(dir, ".uploaded")
	if dir == "" {
		marksPath = filepath.Join(root, ".uploaded-"+slugify(name))
	}
	marks := readMarks(marksPath)
	todo := map[string]string{}
	sort.Strings(photos)
	// The strip is re-uploaded as a whole when any of its photos changed.
	var photoSums []string
	for _, p := range photos {
		sum, err := fileSum(p)
		if err != nil {
			return err
		}
		photoSums = append(photoSums, sum)
	}
	photoMark := strings.Join(photoSums, ",")
	syncPhotos := len(photos) > 0 && (existing == nil || marks["photos"] != photoMark || len(existing.Photos) != len(photos))
	for kind, path := range map[string]string{"song": song, "cover": cover, "character": character, "weather": weather} {
		if path == "" {
			continue
		}
		sum, err := fileSum(path)
		if err != nil {
			return err
		}
		if existing == nil || marks[kind] != sum || existing.MediaPath(kind) == "" {
			todo[kind] = path
		}
	}
	// No cover file? Look the song up on iTunes once and use its album art.
	hasSong := song != "" || (existing != nil && existing.SongPath != "")
	hasCover := cover != "" || (existing != nil && existing.CoverPath != "")
	title, artist := deref(in.SongTitle), deref(in.SongArtist)
	if existing != nil {
		title, artist = or(title, existing.SongTitle), or(artist, existing.SongArtist)
	}
	wantFetch := fetch && hasSong && !hasCover && title != ""
	var parts []string
	for _, k := range MediaKinds {
		if p, ok := todo[k]; ok {
			parts = append(parts, k+" "+filepath.Base(p))
		}
	}
	if wantFetch {
		parts = append(parts, "cover from iTunes")
	}
	if syncPhotos {
		parts = append(parts, fmt.Sprintf("%d photo(s)", len(photos)))
	}
	extra := ""
	if len(parts) > 0 {
		extra = " + upload " + strings.Join(parts, ", ")
	}
	if dryRun {
		log("  • %s %s%s (dry run)", verb, name, extra)
		return nil
	}

	var f *Friend
	if existing == nil {
		if f, err = a.store.CreateFriend(in); err != nil {
			return err
		}
	} else {
		in.Name = nil // keep the name as written in the admin
		if in.Password != nil && existing.CheckPassword(*in.Password) {
			if existing.Code == "" {
				if err := a.store.RememberCode(existing.ID, *in.Password); err != nil {
					return err
				}
			}
			in.Password = nil // same code: skip re-hashing
		}
		if err = a.store.UpdateFriend(existing.ID, in); err != nil {
			return err
		}
		f = existing
	}
	if wantFetch {
		if data, err := fetchCover(title, artist); err != nil {
			log("  ! %s: no album cover found on iTunes (%v) — add cover.jpg to set one", name, err)
		} else {
			if f, err = a.store.FriendByID(f.ID); err != nil {
				return err
			}
			if err := a.storeMedia(f, "cover", "cover.jpg", data); err != nil {
				return fmt.Errorf("cover: %w", err)
			}
		}
	}
	for _, kind := range MediaKinds {
		path, ok := todo[kind]
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if f, err = a.store.FriendByID(f.ID); err != nil {
			return err
		}
		if err := a.storeMedia(f, kind, filepath.Base(path), data); err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		sum, _ := fileSum(path)
		marks[kind] = sum
	}
	if syncPhotos {
		if f, err = a.store.FriendByID(f.ID); err != nil {
			return err
		}
		for _, p := range f.Photos {
			if err := a.removePhoto(f, p.ID); err != nil {
				return err
			}
		}
		for _, p := range photos {
			data, err := os.ReadFile(p)
			if err == nil {
				err = a.addPhoto(f, filepath.Base(p), data)
			}
			if err != nil {
				return fmt.Errorf("photo %s: %w", filepath.Base(p), err)
			}
		}
		marks["photos"] = photoMark
	}
	delete(marks, "photo")
	writeMarks(marksPath, marks)
	log("  ✓ %s %s → /f/%s%s", verb+"d", name, f.Slug, extra)
	return nil
}

// readInfo parses "key: value" lines; keys are lower-cased, spaces become "_".
func readInfo(path string) (map[string]string, error) {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(k)), " ", "_")
		if k == "password" {
			k = "code"
		}
		out[k] = strings.TrimSpace(v)
	}
	return out, nil
}

func fileSum(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func readMarks(path string) map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(path)
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			m[k] = v
		}
	}
	return m
}

func writeMarks(path string, m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + m[k] + "\n")
	}
	os.WriteFile(path, []byte(b.String()), 0o644)
}

// isCoverName reports whether an image in a friend's folder is the album cover
// (cover.jpg, album.png, …) rather than the memory photo.
func isCoverName(name string) bool {
	base := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	return base == "cover" || base == "album" || base == "album cover"
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fetchCover finds the song on the iTunes Search API (free, no key) and
// downloads its album art at 600×600. Only the title and artist are sent.
func fetchCover(title, artist string) ([]byte, error) {
	q := url.Values{"term": {strings.TrimSpace(artist + " " + title)}, "entity": {"song"}, "limit": {"1"}}
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Get("https://itunes.apple.com/search?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Results []struct {
			Art string `json:"artworkUrl100"`
		} `json:"results"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Results) == 0 || out.Results[0].Art == "" {
		return nil, errors.New("no match")
	}
	img, err := client.Get(strings.Replace(out.Results[0].Art, "100x100bb", "600x600bb", 1))
	if err != nil {
		return nil, err
	}
	defer img.Body.Close()
	if img.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artwork: %s", img.Status)
	}
	return io.ReadAll(io.LimitReader(img.Body, 5<<20))
}
