// Package app is the server behind the upload page.
package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	deviceCookie = "immichupload_device"
	mediaCookie  = "immichupload_media"
	// Browsers only accept this prefix over HTTPS and from this exact host, so another
	// subdomain cannot plant its own cookie.
	securePrefix = "__Host-"
	// Browsers cap cookies at 400 days. Every visit renews it, so a device in use stays signed in.
	cookieAge     = 400 * 24 * time.Hour
	photosPerPage = 60
)

// SilenceTimeout closes connections that are not just slow, but silent. Shorter in the tests.
var SilenceTimeout = time.Minute

var (
	tokenPattern   = regexp.MustCompile(`^[\w-]{43}$`)
	uploadPattern  = regexp.MustCompile(`^[0-9a-f-]{36}$`)
	mediaPattern   = regexp.MustCompile(`^(image/(jpeg|png|webp|gif|avif)|video/[\w.+-]+)$`)
	securityHeader = map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' blob: data:; object-src 'none'; " +
			"base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=()",
		"Referrer-Policy":              "no-referrer",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"X-Robots-Tag":                 "noindex, nofollow",
	}
)

// Server is the http.Handler for the page and its API.
type Server struct {
	config       Config
	version      string
	passwordHash [sha256.Size]byte
	store        *store
	immich       *immich
	uploads      *uploads
	limiter      *LoginLimiter
	passes       passes
	warnings     warnings
	mux          *http.ServeMux
	stop         chan struct{}
}

// New prepares the server. files is the built user interface.
func New(config Config, files fs.FS) (*Server, error) {
	static, version, err := loadStaticFiles(files, config.Title, config.Language)
	if err != nil {
		return nil, err
	}
	store, err := openStore(config.DataDir)
	if err != nil {
		return nil, err
	}
	signedOut, err := store.usePassword(config.Password)
	if err != nil {
		store.close()
		return nil, err
	}
	if signedOut > 0 {
		slog.Info("The password has changed, all devices have to sign in again", "devices", signedOut)
	}
	immich := newImmich(config)
	uploads, err := newUploads(config, immich, store)
	if err != nil {
		store.close()
		return nil, err
	}
	s := &Server{
		config: config, version: version, passwordHash: sha256.Sum256([]byte(config.Password)),
		store: store, immich: immich, uploads: uploads, limiter: NewLoginLimiter(), passes: passes{randomBytes(32)},
		mux: http.NewServeMux(), stop: make(chan struct{}),
	}
	s.mux.Handle("/", static)
	s.mux.Handle("GET /healthz", s.api(func(http.ResponseWriter, *http.Request) (any, error) {
		return map[string]bool{"ok": true}, nil
	}))
	s.mux.Handle("/api/", s.api(func(http.ResponseWriter, *http.Request) (any, error) {
		return nil, fail(http.StatusNotFound, "not_found")
	}))
	s.mux.Handle("GET /api/session", s.api(s.session))
	s.mux.Handle("POST /api/session", s.api(s.openSession))
	s.mux.Handle("POST /api/login", s.api(s.login))
	s.mux.Handle("POST /api/logout", s.api(s.signedIn(s.logout)))
	s.mux.Handle("GET /api/photos", s.api(s.signedIn(s.listPhotos)))
	s.mux.Handle("GET /api/photos/{id}/{kind}", s.api(s.sendMedia))
	s.mux.Handle("PUT /api/photos/{id}/favorite", s.api(s.signedIn(s.setFavorite)))
	s.mux.Handle("DELETE /api/photos/{id}/favorite", s.api(s.signedIn(s.setFavorite)))
	s.mux.Handle("POST /api/uploads", s.api(s.signedIn(s.createUpload)))
	s.mux.Handle("GET /api/uploads/{id}", s.api(s.signedIn(func(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
		return s.uploads.status(d, r.PathValue("id"))
	})))
	s.mux.Handle("PUT /api/uploads/{id}", s.api(s.receiveChunk))
	s.mux.Handle("DELETE /api/uploads/{id}", s.api(s.signedIn(func(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
		return struct{}{}, s.uploads.cancel(d, r.PathValue("id"))
	})))
	s.mux.Handle("POST /api/uploads/{id}/finish", s.api(s.signedIn(func(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
		return s.uploads.finish(d, r.PathValue("id"))
	})))
	go s.housekeeping()
	return s, nil
}

// Close ends the background work and closes the database.
func (s *Server) Close() error {
	close(s.stop)
	return s.store.close()
}

// CheckConnection asks Immich for the album, so the log tells right after the start if that works.
func (s *Server) CheckConnection() { s.immich.getInfo() }

func (s *Server) housekeeping() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			if err := s.CleanUp(time.Now()); err != nil {
				slog.Error("Cannot clean up", "error", err)
			}
		}
	}
}

// CleanUp removes everything that has expired by now.
func (s *Server) CleanUp(now time.Time) error {
	// The cookie is gone by then, so nobody can miss the token.
	if err := s.store.removeUnused(now.Add(-cookieAge)); err != nil {
		return err
	}
	devices, err := s.store.listDevices()
	if err != nil {
		return err
	}
	signedIn := map[string]bool{}
	for _, d := range devices {
		signedIn[d.ID] = true
	}
	s.uploads.cleanUp(signedIn, now)
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for name, value := range securityHeader {
		w.Header().Set(name, value)
	}
	if r.ContentLength != 0 {
		// Nobody may keep a connection busy by announcing a body and never sending it. Chunks extend
		// this while data arrives. Requests without a body must not have a deadline, it would also end
		// a long answer.
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(SilenceTimeout))
	}
	s.mux.ServeHTTP(w, r)
}

/* Helpers for the API */

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// api sends the result of a handler as JSON. A nil result means that it has answered itself.
func (s *Server) api(handle handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-App-Version", s.version) // pages that are still open notice an update by this
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameSite(r) {
			s.warnings.log("Refused a request from another website", "origin", r.Header.Get("Origin"), "host", r.Host)
			writeError(w, fail(http.StatusForbidden, "foreign_site"))
			return
		}
		result, err := handle(w, r)
		if err != nil {
			var known *apiError
			if errors.As(err, &known) && known.code == "invalid_request" {
				s.warnings.log("Refused an invalid request, the page may be outdated", "request", r.Method+" "+r.URL.Path, "client", s.clientIP(r))
			}
			writeError(w, logged(err, "request", r.Method+" "+r.URL.Path))
		} else if result != nil {
			writeJSON(w, http.StatusOK, result)
		}
	})
}

func (s *Server) signedIn(handle func(http.ResponseWriter, *http.Request, *device) (any, error)) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		pass, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		d, err := s.deviceWith(forAPI, pass)
		if err != nil {
			return nil, err
		}
		return handle(w, r, d)
	}
}

// deviceWith returns the device a pass belongs to. It fails if that has been signed out since.
func (s *Server) deviceWith(purpose, pass string) (*device, error) {
	if id := s.passes.check(purpose, pass); id != "" {
		if d, err := s.store.deviceByID(id); d != nil || err != nil {
			return d, err
		}
	}
	return nil, fail(http.StatusUnauthorized, "signed_out")
}

func sameSite(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host == r.Host
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	var known *apiError
	if !errors.As(err, &known) {
		known = &apiError{status: http.StatusInternalServerError, code: "server_error"}
	}
	body := map[string]any{"error": known.code}
	for name, value := range known.details {
		body[name] = value
	}
	writeJSON(w, known.status, body)
}

// warnings are about requests that anybody can send. To keep them from filling the disk, each one is
// logged once a minute at most, and shortened.
type warnings struct {
	mutex sync.Mutex
	last  map[string]time.Time
}

func (w *warnings) log(message string, details ...string) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if time.Since(w.last[message]) < time.Minute {
		return
	}
	if w.last == nil {
		w.last = map[string]time.Time{}
	}
	w.last[message] = time.Now()
	values := make([]any, len(details))
	for i, detail := range details {
		values[i] = detail[:min(len(detail), 100)]
	}
	slog.Warn(message, values...)
}

// logged writes an unexpected error to the log and returns what the browser may know about it.
func logged(err error, details ...any) error {
	var known *apiError
	if errors.As(err, &known) {
		return err
	}
	if !isDisconnect(err) {
		slog.Error("Unexpected error", append(details, "error", err)...)
	}
	return fail(http.StatusInternalServerError, "server_error")
}

func isDisconnect(err error) bool {
	// Not net.Error, because errors of the file system match that as well.
	var network *net.OpError
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled) || errors.As(err, &network)
}

func readJSON(w http.ResponseWriter, r *http.Request, result any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return fail(http.StatusUnsupportedMediaType, "invalid_request")
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10_000)).Decode(result) != nil {
		return fail(http.StatusBadRequest, "invalid_request")
	}
	return nil
}

/* Signing in */

// lastForwarded returns the entry our own reverse proxy added. Everything before it can be forged.
func (s *Server) lastForwarded(r *http.Request, name string) string {
	if !s.config.TrustProxy {
		return ""
	}
	value := strings.Join(r.Header.Values(name), ",")
	return strings.TrimSpace(value[strings.LastIndex(value, ",")+1:])
}

func (s *Server) clientIP(r *http.Request) string {
	if forwarded := s.lastForwarded(r, "X-Forwarded-For"); forwarded != "" {
		return forwarded
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (s *Server) isHTTPS(r *http.Request) bool {
	return s.lastForwarded(r, "X-Forwarded-Proto") == "https"
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, name, value string, age time.Duration) {
	cookie := http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(age.Seconds()),
	}
	if s.isHTTPS(r) {
		cookie.Secure = true
		if _, err := r.Cookie(name); err == nil {
			// Left over from a visit without HTTPS
			old := cookie
			old.Value, old.MaxAge = "", -1
			http.SetCookie(w, &old)
		}
		cookie.Name = securePrefix + name
	}
	http.SetCookie(w, &cookie)
}

func (s *Server) cookie(r *http.Request, name string) string {
	names := []string{securePrefix + name, name}
	if s.isHTTPS(r) {
		names = names[:1] // the other one could come from another subdomain
	}
	for _, name := range names {
		if cookie, err := r.Cookie(name); err == nil {
			return cookie.Value
		}
	}
	return ""
}

func (s *Server) deviceToken(r *http.Request) string {
	if token := s.cookie(r, deviceCookie); tokenPattern.MatchString(token) {
		return token
	}
	return ""
}

// session tells a device what it has to sign to open a session, or why it has to sign in.
func (s *Server) session(_ http.ResponseWriter, r *http.Request) (any, error) {
	token := s.deviceToken(r)
	d, err := s.store.findDevice(token)
	if err != nil {
		return nil, err
	}
	if d != nil {
		challenge := s.passes.issue(forChallenge, d.ID, challengeLifetime)
		return map[string]any{"signedIn": false, "name": d.Name, "challenge": challenge}, nil
	}
	name, err := s.store.lockedName(token)
	if err != nil || name == "" {
		return map[string]any{"signedIn": false}, err
	}
	return map[string]any{"signedIn": false, "passwordChanged": true, "name": name}, nil
}

// openSession gives a device its passes, after it has proven that it still has its key.
func (s *Server) openSession(w http.ResponseWriter, r *http.Request) (any, error) {
	var input struct {
		Challenge string
		Signature []byte
	}
	if err := readJSON(w, r, &input); err != nil {
		return nil, err
	}
	token := s.deviceToken(r)
	d, err := s.store.findDevice(token)
	if err != nil {
		return nil, err
	}
	if d == nil || s.passes.check(forChallenge, input.Challenge) != d.ID {
		return nil, fail(http.StatusUnauthorized, "signed_out")
	}
	if !signedBy(d.PublicKey, input.Challenge, input.Signature) {
		slog.Warn("Refused a device without the right key, its cookie may have been copied", "name", d.Name, "client", s.clientIP(r))
		return nil, fail(http.StatusUnauthorized, "signed_out")
	}
	if err := s.store.touchDevice(d.ID); err != nil {
		return nil, err
	}
	s.setCookie(w, r, deviceCookie, token, cookieAge)
	s.setCookie(w, r, mediaCookie, s.passes.issue(forMedia, d.ID, ProofLifetime), ProofLifetime)
	result := map[string]any{
		"signedIn": true, "name": d.Name, "chunkSize": s.config.ChunkSize,
		"pass": s.passes.issue(forAPI, d.ID, ProofLifetime), "passSeconds": ProofLifetime.Seconds(),
	}
	if s.config.ShowVersion {
		result["version"] = Version
	}
	info, err := s.immich.getInfo()
	if err != nil {
		var known *apiError
		if !errors.As(err, &known) {
			return nil, err
		}
		result["problem"] = known.code
		return result, nil
	}
	result["albumName"] = info.albumName
	result["canView"] = info.canView
	return result, nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) (any, error) {
	var input struct {
		Name, Password string
		PublicKey      []byte
	}
	if err := readJSON(w, r, &input); err != nil {
		return nil, err
	}
	name := []rune(strings.Join(strings.Fields(input.Name), " "))
	if len(name) == 0 {
		return nil, fail(http.StatusBadRequest, "name_missing")
	}
	name = name[:min(len(name), 40)]
	if parsePublicKey(input.PublicKey) == nil {
		return nil, fail(http.StatusBadRequest, "invalid_request")
	}

	ip := s.clientIP(r)
	oldToken := s.deviceToken(r)
	known, err := s.store.knows(oldToken)
	if err != nil {
		return nil, err
	}
	client := ip
	if known {
		client = "device " + hashToken(oldToken)[:16]
	}
	if wait := s.limiter.Attempt(client, known, time.Now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return nil, &apiError{
			status: http.StatusTooManyRequests, code: "too_many_attempts",
			details: map[string]any{"minutes": int(math.Ceil(wait.Minutes()))},
		}
	}
	hash := sha256.Sum256([]byte(input.Password))
	if subtle.ConstantTimeCompare(hash[:], s.passwordHash[:]) != 1 {
		slog.Warn("Wrong password", "client", ip)
		return nil, fail(http.StatusUnauthorized, "wrong_password")
	}
	s.limiter.succeeded(client, known)

	token, err := s.store.createDevice(string(name), input.PublicKey, oldToken)
	if err != nil {
		return nil, err
	}
	s.setCookie(w, r, deviceCookie, token, cookieAge)
	slog.Info("Signed in", "name", string(name), "client", ip)
	return struct{}{}, nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, d *device) (any, error) {
	if _, err := s.store.revoke(d.ID); err != nil {
		return nil, err
	}
	slog.Info("Signed out", "name", d.Name)
	s.setCookie(w, r, deviceCookie, "", -time.Second)
	s.setCookie(w, r, mediaCookie, "", -time.Second)
	// Photos should not stay behind on a shared computer.
	w.Header().Set("Clear-Site-Data", `"cache"`)
	return struct{}{}, nil
}

/* Uploading */

func (s *Server) createUpload(w http.ResponseWriter, r *http.Request, d *device) (any, error) {
	var input struct {
		Name         string
		Size         int64
		LastModified int64
	}
	if err := readJSON(w, r, &input); err != nil {
		return nil, err
	}
	created, err := s.uploads.create(d, input.Name, input.Size, input.LastModified)
	var refused *apiError
	if errors.As(err, &refused) {
		slog.Warn("Upload refused", "reason", refused.code, "name", d.Name, "file", input.Name, "bytes", input.Size)
	}
	return created, err
}

func (s *Server) receiveChunk(w http.ResponseWriter, r *http.Request) (any, error) {
	body := &patientReader{r.Body, http.NewResponseController(w)}
	var rest io.Reader = r.Body // no patience with strangers
	result, err := s.signedIn(func(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
		rest = body
		offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
		if err != nil || !uploadPattern.MatchString(r.PathValue("id")) {
			return nil, fail(http.StatusBadRequest, "invalid_request")
		}
		return s.uploads.appendChunk(d, r.PathValue("id"), offset, body)
	})(w, r)
	if err != nil {
		if r.ContentLength >= 0 && r.ContentLength <= s.config.ChunkSize {
			// Closing while the browser is still sending would lose this answer, so read the rest of a
			// normal chunk. Anything larger is cut off.
			io.Copy(io.Discard, rest)
		} else {
			w.Header().Set("Connection", "close")
		}
	}
	return result, err
}

// patientReader allows any duration, as long as data keeps coming in.
type patientReader struct {
	io.Reader
	controller *http.ResponseController
}

func (r *patientReader) Read(buffer []byte) (int, error) {
	r.controller.SetReadDeadline(time.Now().Add(SilenceTimeout))
	return r.Reader.Read(buffer)
}

/* Looking at earlier uploads */

func (s *Server) listPhotos(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
	before, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	if err != nil {
		before = math.MaxInt64
	}
	info, err := s.immich.getInfo()
	if err != nil {
		return nil, err
	}
	onlyFavorites, count := r.URL.Query().Get("favorites") == "true", s.store.countPhotos
	if onlyFavorites {
		count = s.store.countFavorites
	}
	photos, err := s.store.listPhotos(d.ID, onlyFavorites, before, photosPerPage)
	if err != nil {
		return nil, err
	}
	total, err := count(d.ID)
	if err != nil {
		return nil, err
	}
	for i := range photos {
		photos[i].Video = info.isVideo(photos[i].Name)
	}
	result := map[string]any{"photos": photos, "total": total}
	if len(photos) == photosPerPage {
		result["next"] = photos[len(photos)-1].cursor
	}
	return result, nil
}

// setFavorite gives a photo a heart or takes it away. Only the device itself sees it, Immich does not know.
func (s *Server) setFavorite(_ http.ResponseWriter, r *http.Request, d *device) (any, error) {
	id := r.PathValue("id")
	allowed, err := s.store.hasUploaded(d.ID, id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, fail(http.StatusNotFound, "not_found")
	}
	favorite := r.Method == http.MethodPut
	if err := s.store.setFavorite(d.ID, id, favorite); err != nil {
		return nil, err
	}
	return map[string]any{"favorite": favorite}, nil
}

// sendMedia passes a photo or video on from Immich, but only to the device that uploaded it.
func (s *Server) sendMedia(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.deviceWith(forMedia, s.cookie(r, mediaCookie))
	if err != nil {
		return nil, err
	}
	id, kind := r.PathValue("id"), r.PathValue("kind")
	if mediaRoutes[kind] == "" || !uuidPattern.MatchString(id) {
		return nil, fail(http.StatusNotFound, "not_found")
	}
	allowed, err := s.store.hasUploaded(d.ID, id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, fail(http.StatusNotFound, "not_found")
	}
	header := w.Header()
	// The browser keeps pictures but has to ask every time, so nothing is shown after signing out.
	etag := `"` + id + "-" + kind + `"`
	if kind != "video" && r.Header.Get("If-None-Match") == etag {
		header.Set("Cache-Control", "private, no-cache")
		header.Set("Etag", etag)
		w.WriteHeader(http.StatusNotModified)
		return nil, nil
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	timer := time.AfterFunc(apiTimeout, cancel)
	media, err := s.immich.media(ctx, id, kind, r.Header.Get("Range"))
	if !timer.Stop() && err != nil {
		slog.Error("Immich took too long", "asset", id, "kind", kind)
	}
	if err != nil {
		return nil, err
	}
	defer media.Body.Close()
	contentType := strings.TrimSpace(strings.Split(media.Header.Get("Content-Type"), ";")[0])
	if !mediaPattern.MatchString(contentType) {
		slog.Error("Immich sent an unexpected type", "type", contentType, "asset", id, "kind", kind)
		return nil, fail(http.StatusBadGateway, "immich_unreachable")
	}
	header.Set("Content-Type", contentType)
	header.Set("Cache-Control", "private, no-cache")
	if kind != "video" {
		header.Set("Etag", etag)
	}
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := media.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}
	w.WriteHeader(media.StatusCode)
	// Skipping in a video or closing the page ends the transfer early, that is not an error.
	controller := http.NewResponseController(w)
	io.Copy(&patientWriter{w, controller}, media.Body)
	controller.SetWriteDeadline(time.Time{}) // the connection may be used again
	return nil, nil
}

type patientWriter struct {
	io.Writer
	controller *http.ResponseController
}

func (w *patientWriter) Write(data []byte) (int, error) {
	w.controller.SetWriteDeadline(time.Now().Add(SilenceTimeout))
	return w.Writer.Write(data)
}
