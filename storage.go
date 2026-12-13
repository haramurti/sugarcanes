package sugarcubes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Storage is a tiny client for Supabase Storage (private bucket, service-role key).
// Files are never public: readers get a short-lived signed URL after the app checks access.
type Storage struct {
	base   string // https://<project>.supabase.co/storage/v1
	key    string
	bucket string
	http   *http.Client
}

func NewStorage(supabaseURL, serviceKey, bucket string) *Storage {
	if supabaseURL == "" || serviceKey == "" {
		return nil
	}
	return &Storage{
		base:   strings.TrimRight(supabaseURL, "/") + "/storage/v1",
		key:    serviceKey,
		bucket: bucket,
		http:   &http.Client{Timeout: 60 * time.Second},
	}
}

func (s *Storage) do(method, path, contentType string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequest(method, s.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("apikey", s.key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("storage %s %s: %d %s", method, path, res.StatusCode, out)
	}
	return out, nil
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (s *Storage) Upload(path, contentType string, data []byte) error {
	req := "/object/" + url.PathEscape(s.bucket) + "/" + escapePath(path)
	_, err := s.do(http.MethodPost, req, contentType, bytes.NewReader(data))
	return err
}

func (s *Storage) Delete(path string) error {
	if path == "" {
		return nil
	}
	body, _ := json.Marshal(map[string][]string{"prefixes": {path}})
	_, err := s.do(http.MethodDelete, "/object/"+url.PathEscape(s.bucket), "application/json", bytes.NewReader(body))
	return err
}

func (s *Storage) SignedURL(path string, ttl time.Duration) (string, error) {
	body, _ := json.Marshal(map[string]int{"expiresIn": int(ttl.Seconds())})
	out, err := s.do(http.MethodPost, "/object/sign/"+url.PathEscape(s.bucket)+"/"+escapePath(path), "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	var r struct {
		SignedURL string `json:"signedURL"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.SignedURL == "" {
		return "", errors.New("storage: no signed URL in response")
	}
	return s.base + r.SignedURL, nil
}

// SignedUploadURL returns a one-time link a browser can PUT a single new file to.
func (s *Storage) SignedUploadURL(path string) (string, error) {
	out, err := s.do(http.MethodPost, "/object/upload/sign/"+url.PathEscape(s.bucket)+"/"+escapePath(path), "application/json", strings.NewReader("{}"))
	if err != nil {
		return "", err
	}
	var r struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.URL == "" {
		return "", errors.New("storage: no upload URL in response")
	}
	return s.base + r.URL, nil
}

// Head returns the first bytes of a stored file and its full size.
func (s *Storage) Head(path string) ([]byte, int64, error) {
	req, err := http.NewRequest(http.MethodGet, s.base+"/object/"+url.PathEscape(s.bucket)+"/"+escapePath(path), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("apikey", s.key)
	req.Header.Set("Range", "bytes=0-511")
	res, err := s.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, 0, fmt.Errorf("storage: reading %s: %d", path, res.StatusCode)
	}
	size := res.ContentLength
	if cr := res.Header.Get("Content-Range"); cr != "" { // "bytes 0-511/12345"
		if n, err := strconv.ParseInt(cr[strings.LastIndex(cr, "/")+1:], 10, 64); err == nil {
			size = n
		}
	}
	head, err := io.ReadAll(io.LimitReader(res.Body, 512))
	return head, size, err
}
