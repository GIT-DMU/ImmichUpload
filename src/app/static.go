package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".woff2":       "font/woff2",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json",
}

type staticFile struct {
	contentType, etag, cacheControl string
	content                         []byte
}

// staticFiles holds the whole user interface in memory, so a request can never reach other files.
type staticFiles map[string]staticFile

// loadStaticFiles also returns the version of the user interface.
func loadStaticFiles(files fs.FS, title, language string) (result staticFiles, version string, err error) {
	result = staticFiles{}
	add := func(route string, content []byte) {
		sum := sha256.Sum256(content)
		cacheControl := "no-cache"
		if strings.HasPrefix(route, "/assets/") {
			cacheControl = "public, max-age=31536000, immutable" // the name contains a hash
		}
		contentType := contentTypes[path.Ext(route)]
		if route == "/" {
			contentType = contentTypes[".html"]
		}
		result[route] = staticFile{contentType, `"` + hex.EncodeToString(sum[:8]) + `"`, cacheControl, content}
	}
	err = fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			return err
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if name == "index.html" {
			// The names of the scripts and styles in it contain hashes, so it changes with every one of them.
			sum := sha256.Sum256(content)
			version = hex.EncodeToString(sum[:8])
			page := strings.NewReplacer("{{title}}", html.EscapeString(title), "{{language}}", language, "{{version}}", version)
			add("/", []byte(page.Replace(string(content))))
			return nil
		}
		add("/"+name, content)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if _, found := result["/"]; !found {
		return nil, "", errors.New("the user interface is missing, run \"npm run build\" in src/web before \"go build\"")
	}
	manifest, err := json.Marshal(webManifest(title, language))
	if err != nil {
		return nil, "", err
	}
	add("/manifest.webmanifest", manifest)
	return result, version, nil
}

func (files staticFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	file, found := files[r.URL.Path]
	if !found {
		writeError(w, fail(http.StatusNotFound, "not_found"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, fail(http.StatusMethodNotAllowed, "not_allowed"))
		return
	}
	header := w.Header()
	header.Set("Content-Type", file.contentType)
	header.Set("Cache-Control", file.cacheControl)
	header.Set("Etag", file.etag)
	if r.Header.Get("If-None-Match") == file.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	header.Set("Content-Length", strconv.Itoa(len(file.content)))
	if r.Method == http.MethodGet {
		controller := http.NewResponseController(w)
		controller.SetWriteDeadline(time.Now().Add(SilenceTimeout))
		w.Write(file.content)
		controller.Flush()
		controller.SetWriteDeadline(time.Time{}) // the connection may be used again
	}
}

func webManifest(title, language string) map[string]any {
	icon := func(name, size string) map[string]string {
		return map[string]string{"src": "/icons/" + name + ".png", "sizes": size, "type": "image/png"}
	}
	maskable := icon("icon-maskable-512", "512x512")
	maskable["purpose"] = "maskable"
	return map[string]any{
		"id": "/", "lang": language, "name": title, "short_name": title, "start_url": "/", "scope": "/",
		"display": "standalone", "background_color": "#ffffff", "theme_color": "#ffffff",
		"icons": []any{icon("icon-192", "192x192"), icon("icon-512", "512x512"), maskable},
		// Android: puts the app into the share sheet of the gallery. Handled in sw.js.
		"share_target": map[string]any{
			"action": "/share", "method": "POST", "enctype": "multipart/form-data",
			"params": map[string]any{
				"files": []any{map[string]any{"name": "files", "accept": []string{"image/*", "video/*"}}},
			},
		},
	}
}
