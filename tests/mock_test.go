package tests

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const testAlbum = "11111111-2222-4333-8444-555555555555"

type mockUpload struct{ id, checksum, name, createdAt string }

// mockImmich stands in for the Immich endpoints the app uses and validates requests like Immich 3.
type mockImmich struct {
	*httptest.Server
	mutex       sync.Mutex
	permissions []string
	assets      map[string]string // checksum -> id
	files       map[string][]byte // id -> content
	album       map[string]bool
	uploads     []mockUpload
	failNext    int
	delay       time.Duration
	mediaType   string
}

func newMockImmich(t *testing.T) *mockImmich {
	m := &mockImmich{
		permissions: []string{"album.read", "albumAsset.create", "asset.upload", "asset.view"},
		assets:      map[string]string{}, files: map[string][]byte{}, album: map[string]bool{},
	}
	mux := http.NewServeMux()
	send := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	}
	reply := func(pattern string, body func() any) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { send(w, 200, body()) })
	}
	reply("GET /api/server/version", func() any { return map[string]int{"major": 3} })
	reply("GET /api/api-keys/me", func() any { return map[string]any{"permissions": m.permissions} })
	reply("GET /api/albums/"+testAlbum, func() any { return map[string]string{"albumName": "Familie 2026"} })
	reply("GET /api/server/media-types", func() any {
		return map[string][]string{"image": {".jpg", ".jpeg", ".heic"}, "video": {".mp4", ".mov"}}
	})
	media := func(contentType string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			m.mutex.Lock()
			file, found := m.files[r.PathValue("id")]
			override := m.mediaType
			m.mutex.Unlock()
			if !found {
				send(w, 404, map[string]string{"message": "Asset media not found"})
				return
			}
			if override != "" {
				contentType = override
			}
			w.Header().Set("Content-Type", contentType)
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
		}
	}
	mux.HandleFunc("GET /api/assets/{id}/thumbnail", media("image/jpeg"))
	mux.HandleFunc("GET /api/assets/{id}/video/playback", media("video/mp4"))
	mux.HandleFunc("POST /api/assets", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(m.delay)
		m.mutex.Lock()
		defer m.mutex.Unlock()
		if m.failNext > 0 {
			m.failNext--
			io.Copy(io.Discard, r.Body)
			send(w, 503, map[string]string{"message": "Maintenance"})
			return
		}
		file, header, err := r.FormFile("assetData")
		if err != nil || r.FormValue("fileCreatedAt") == "" || r.FormValue("fileModifiedAt") == "" || r.ContentLength <= 0 {
			send(w, 400, map[string]string{"message": "Bad Request"})
			return
		}
		data, _ := io.ReadAll(file)
		sum := checksum(data)
		id, known := m.assets[sum]
		if !known {
			id = newUUID()
		}
		m.assets[sum], m.files[id] = id, data
		m.uploads = append(m.uploads, mockUpload{id, sum, header.Filename, r.FormValue("fileCreatedAt")})
		send(w, 201, map[string]string{"id": id})
	})
	mux.HandleFunc("PUT /api/albums/"+testAlbum+"/assets", func(w http.ResponseWriter, r *http.Request) {
		m.mutex.Lock()
		defer m.mutex.Unlock()
		var body struct{ IDs []string }
		json.NewDecoder(r.Body).Decode(&body)
		id := body.IDs[0]
		result := map[string]any{"id": id, "success": !m.album[id]}
		if m.album[id] {
			result["error"] = "duplicate"
		}
		m.album[id] = true
		send(w, 200, []any{result})
	})
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "key" {
			send(w, 401, map[string]string{"message": "Invalid API key"})
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *mockImmich) last() mockUpload {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.uploads[len(m.uploads)-1]
}

func newUUID() string {
	id := hex.EncodeToString(randomBytes(16))
	return id[:8] + "-" + id[8:12] + "-4" + id[13:16] + "-8" + id[17:20] + "-" + id[20:]
}

func randomBytes(count int) []byte {
	data := make([]byte, count)
	rand.Read(data)
	return data
}

func checksum(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}
