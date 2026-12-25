package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

const testPassword = "correct horse"

func init() {
	silenceTimeout = 2 * time.Second
	hashRounds = 1000
}

var testLanguages = []string{"de", "en"}

type testApp struct {
	*testing.T
	server *Server
	url    string
	immich *mockImmich
	dir    string
	cookie string
}

type reply struct {
	status int
	header http.Header
	raw    []byte
	body   map[string]any
}

func start(t *testing.T) *testApp {
	t.Parallel()
	a := &testApp{T: t, immich: newMockImmich(t), dir: t.TempDir()}
	env := map[string]string{
		"IMMICH_URL": a.immich.URL + "/api/", "IMMICH_API_KEY": "key", "IMMICH_ALBUM_ID": testAlbum,
		"UPLOAD_PASSWORD": testPassword, "APP_TITLE": "Fotos <Familie>", "TRUST_PROXY": "true",
		"APP_LANGUAGE": "DE", "MAX_FILE_SIZE_MB": "5", "CHUNK_SIZE_MB": "1", "DATA_DIR": a.dir,
	}
	config, err := LoadConfig(func(name string) string { return env[name] }, testLanguages)
	a.must(err)
	a.server, err = New(config, fstest.MapFS{
		"index.html":      {Data: []byte(`<html lang="{{language}}"><title>{{title}}</title>`)},
		"assets/a-123.js": {Data: []byte("1")},
		".gitkeep":        {},
	})
	a.must(err)
	server := httptest.NewServer(a.server)
	a.url = server.URL
	t.Cleanup(func() { server.Close(); a.server.Close() })
	a.cookie = a.signIn()
	return a
}

func (a *testApp) must(err error) {
	a.Helper()
	if err != nil {
		a.Fatal(err)
	}
}

func (a *testApp) equal(got, want any) {
	a.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		a.Fatalf("got %v, want %v", got, want)
	}
}

func (a *testApp) call(method, route string, body any, headers ...string) reply {
	a.Helper()
	var reader io.Reader
	contentType := ""
	switch value := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(value)
	default:
		data, _ := json.Marshal(value)
		reader, contentType = bytes.NewReader(data), "application/json"
	}
	request, err := http.NewRequest(method, a.url+route, reader)
	a.must(err)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Cookie", a.cookie)
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response, err := http.DefaultClient.Do(request)
	a.must(err)
	defer response.Body.Close()
	result := reply{status: response.StatusCode, header: response.Header}
	result.raw, err = io.ReadAll(response.Body)
	a.must(err)
	json.Unmarshal(result.raw, &result.body)
	return result
}

func (a *testApp) login(password, ip string, headers ...string) reply {
	a.Helper()
	return a.call("POST", "/api/login", map[string]string{"name": " Oma ", "password": password},
		append([]string{"X-Forwarded-For", ip, "Cookie", ""}, headers...)...)
}

func (a *testApp) signIn() string {
	a.Helper()
	result := a.login(testPassword, "10.0.0.1")
	a.equal(result.status, 200)
	return strings.Split(result.header.Get("Set-Cookie"), ";")[0]
}

func (a *testApp) create(name string, size int) string {
	a.Helper()
	result := a.call("POST", "/api/uploads", map[string]any{"name": name, "size": size, "lastModified": 1e12})
	a.equal(result.status, 200)
	return "/api/uploads/" + result.body["id"].(string)
}

func (a *testApp) send(data []byte, name string) string {
	a.Helper()
	url := a.create(name, len(data))
	for offset := 0; offset < len(data); offset += megabyte {
		part := a.call("PUT", fmt.Sprintf("%s?offset=%d", url, offset), data[offset:min(offset+megabyte, len(data))])
		a.equal(part.status, 200)
	}
	return url
}

func (a *testApp) upload(data []byte, name string) reply {
	a.Helper()
	return a.call("POST", a.send(data, name)+"/finish", nil)
}

func (a *testApp) incoming() int {
	entries, err := os.ReadDir(filepath.Join(a.dir, "incoming"))
	a.must(err)
	return len(entries)
}

func TestConfigReportsEveryProblem(t *testing.T) {
	env := map[string]string{"UPLOAD_PASSWORD": "short", "CHUNK_SIZE_MB": "x", "APP_LANGUAGE": "fr"}
	_, err := LoadConfig(func(name string) string { return env[name] }, testLanguages)
	for _, name := range []string{"IMMICH_URL", "IMMICH_API_KEY", "IMMICH_ALBUM_ID", "UPLOAD_PASSWORD", "CHUNK_SIZE_MB", `"fr" is not supported, available: de, en`} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not mentioned in: %v", name, err)
		}
	}
	env = map[string]string{"IMMICH_API_KEY": "secret\nkey"}
	if _, err = LoadConfig(func(name string) string { return env[name] }, testLanguages); strings.Contains(err.Error(), "secret") {
		t.Error("the API key must not be printed")
	}
}

func TestLanguageDefaultsToEnglish(t *testing.T) {
	env := map[string]string{
		"IMMICH_URL": "http://immich", "IMMICH_API_KEY": "key", "IMMICH_ALBUM_ID": testAlbum, "UPLOAD_PASSWORD": testPassword,
	}
	config, err := LoadConfig(func(name string) string { return env[name] }, testLanguages)
	if err != nil || config.Language != "en" {
		t.Fatal(config.Language, err)
	}
}

func TestSignInSetsLongLivedCookieAndStoresOnlyHash(t *testing.T) {
	a := start(t)
	cookie := a.login(testPassword, "10.1.0.1", "X-Forwarded-Proto", "https").header.Get("Set-Cookie")
	if !regexp.MustCompile(`^__Host-immichupload_device=[\w-]{43}; Path=/; Max-Age=34560000; HttpOnly; Secure; SameSite=Strict$`).MatchString(cookie) {
		t.Fatal(cookie)
	}
	value := strings.Split(cookie, ";")[0]
	session := a.call("GET", "/api/session", nil, "Cookie", value)
	a.equal(session.body["name"], "Oma")
	a.equal(session.body["albumName"], "Familie 2026")
	files, _ := filepath.Glob(filepath.Join(a.dir, "immichupload.db*"))
	for _, file := range files {
		content, err := os.ReadFile(file)
		a.must(err)
		if bytes.Contains(content, []byte(strings.Split(value, "=")[1])) {
			t.Fatal("the token is stored in", file)
		}
	}
}

func TestCookieFromAVisitWithoutHTTPSIsReplaced(t *testing.T) {
	a := start(t)
	result := a.login(testPassword, "10.0.0.2", "Cookie", a.cookie, "X-Forwarded-Proto", "https")
	a.equal(result.status, 200)
	cookies := result.header.Values("Set-Cookie")
	a.equal(len(cookies), 2)
	a.equal(strings.HasPrefix(cookies[0], cookieName+"=;"), true)
	a.equal(strings.HasPrefix(cookies[1], secureCookieName+"="), true)
}

func TestEverythingNeedsAValidDevice(t *testing.T) {
	a := start(t)
	id := a.upload([]byte("x"), "a.jpg").body["id"].(string)
	for _, cookie := range []string{"", "immichupload_device=" + strings.Repeat("a", 43)} {
		for _, route := range []string{"GET /api/photos", "GET /api/photos/" + id + "/preview", "POST /api/uploads", "PUT /api/uploads/" + id} {
			method, path, _ := strings.Cut(route, " ")
			a.equal(a.call(method, path, nil, "Cookie", cookie).status, 401)
		}
	}
}

func TestRevokingAndSigningOut(t *testing.T) {
	a := start(t)
	result := a.call("POST", "/api/logout", nil)
	a.equal(result.header.Get("Clear-Site-Data"), `"cache"`)
	a.equal(a.call("GET", "/api/session", nil).body["signedIn"], false)

	a.cookie = a.signIn()
	other, err := openStore(a.dir) // like the command line does
	a.must(err)
	defer other.close()
	count, err := other.revokeAll()
	a.must(err)
	a.equal(count, 1)
	a.equal(a.call("GET", "/api/session", nil).body["signedIn"], false)
}

func TestNewPasswordSignsEveryoneOut(t *testing.T) {
	a := start(t)
	a.equal(a.upload([]byte("photo"), "a.jpg").status, 200)
	total := func(cookie string) any { return a.call("GET", "/api/photos", nil, "Cookie", cookie).body["total"] }
	other := a.signIn()
	use := func(password string) int64 {
		count, err := a.server.store.usePassword(password)
		a.must(err)
		return count
	}
	a.equal(use(testPassword), 0)
	a.equal(total(a.cookie), 1)

	a.equal(use("something new"), 2)
	a.equal(a.call("GET", "/api/photos", nil).status, 401)
	a.equal(a.call("GET", "/api/session", nil).body, map[string]any{"signedIn": false, "passwordChanged": true, "name": "Oma"})
	a.equal(a.call("GET", "/api/session", nil, "Cookie", "").body, map[string]any{"signedIn": false})
	a.equal(use("something new"), 0)

	signIn := func(name, cookie string) string {
		result := a.call("POST", "/api/login", map[string]string{"name": name, "password": testPassword}, "Cookie", cookie)
		a.equal(result.status, 200)
		return strings.Split(result.header.Get("Set-Cookie"), ";")[0]
	}
	// The same browser and name get their uploads back, but only once and nobody else does.
	a.equal(total(signIn("Oma", "")), 0)
	a.equal(total(signIn("Oma", other)), 0)
	again := signIn("Oma", a.cookie)
	a.equal(total(again), 1)
	a.equal(total(signIn("Oma", a.cookie)), 0)

	a.equal(use("yet another one"), 4)
	a.equal(total(signIn("Opa", again)), 0)
	a.equal(total(signIn("Oma", again)), 0)
}

func TestPlainCookieDoesNotCountOverHTTPS(t *testing.T) {
	a := start(t)
	a.equal(a.call("GET", "/api/session", nil).body["signedIn"], true)
	planted := a.call("GET", "/api/session", nil, "X-Forwarded-Proto", "https")
	a.equal(planted.body["signedIn"], false)
	a.equal(planted.header.Get("Set-Cookie"), "")
	a.equal(a.call("GET", "/api/photos", nil, "X-Forwarded-Proto", "https").status, 401)
}

func TestSilentConnectionsAreClosed(t *testing.T) {
	a := start(t)
	chunk := "PUT /api/uploads/" + newUUID() + "?offset=0"
	for _, request := range []string{"GET /", "POST /", chunk, "POST /api/login\r\nSec-Fetch-Site: cross-site"} {
		line, extra, _ := strings.Cut(request, "\r\n")
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			connection, err := net.Dial("tcp", strings.TrimPrefix(a.url, "http://"))
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			fmt.Fprintf(connection, "%s HTTP/1.1\r\nHost: x\r\nContent-Length: 100000\r\nX-Extra: 1\r\n%s\r\n\r\n", line, extra)
			go func() {
				// A single byte now and then must not help.
				for range 40 {
					time.Sleep(silenceTimeout / 4)
					if _, err := connection.Write([]byte("x")); err != nil {
						return
					}
				}
			}()
			connection.SetReadDeadline(time.Now().Add(3 * silenceTimeout))
			if _, err := io.Copy(io.Discard, connection); err != nil && strings.Contains(err.Error(), "timeout") {
				t.Fatal("still open")
			}
		})
	}
}

func TestBusyUploadsAreLimited(t *testing.T) {
	a := start(t)
	d, err := a.server.store.findDevice(strings.SplitN(a.cookie, "=", 2)[1])
	a.must(err)
	for range maxOpenPerDevice {
		a.create("a.jpg", 10)
	}
	a.server.uploads.mutex.Lock()
	for _, open := range a.server.uploads.open {
		open.receiving = true
	}
	a.server.uploads.mutex.Unlock()
	_, err = a.server.uploads.create(d, "b.jpg", 10, 0)
	a.equal(err, "busy")
	a.equal(a.server.uploads.arriving, 0)
}

func TestWrongPasswordsAreBlockedPerClient(t *testing.T) {
	a := start(t)
	for range 10 {
		a.equal(a.login("wrong", "10.9.9.9").status, 401)
	}
	a.equal(a.login(testPassword, "10.9.9.9").status, 429)
	// A forged first entry does not help, only the entry added by the proxy counts.
	a.equal(a.login(testPassword, "1.2.3.4, 10.9.9.9").status, 429)
	a.equal(a.login(testPassword, "10.9.9.8").status, 200)
}

func TestLimiterCountsIPv6NetworksAndCapsTheTotal(t *testing.T) {
	limiter, now := newLoginLimiter(), time.Now()
	for i := range 10 {
		if limiter.attempt(fmt.Sprintf("2001:db8:0:1::%x", i+1), now) != 0 {
			t.Fatal("blocked too early")
		}
	}
	if limiter.attempt("2001:db8:0:1:ffff::1", now) == 0 {
		t.Fatal("the same /64 has to be blocked")
	}
	for i := range 190 {
		if limiter.attempt(fmt.Sprintf("10.0.%d.1", i), now) != 0 {
			t.Fatal("blocked too early")
		}
	}
	for i := range 1000 {
		if limiter.attempt(fmt.Sprintf("2001:db8:1:%x::1", i), now) == 0 {
			t.Fatal("the total has to be capped")
		}
	}
	if clientKey("192.0.2.7:1234") != "192.0.2.7" || clientKey("[2001:db8::1]:1234") != clientKey("2001:db8::2") {
		t.Fatal("the port must not matter")
	}
	if len(limiter.clients) > 200 {
		t.Fatal("blocked attempts must not use memory")
	}
	if limiter.attempt("192.0.2.1", now.Add(limiterWindow)) != 0 {
		t.Fatal("the block has to end")
	}
}

func TestOtherWebsitesAreRefused(t *testing.T) {
	a := start(t)
	for _, header := range [][2]string{{"Origin", "https://evil.example"}, {"Origin", "null"}, {"Sec-Fetch-Site", "cross-site"}} {
		a.equal(a.call("POST", "/api/logout", nil, header[0], header[1]).body["error"], "foreign_site")
	}
}

func TestFileArrivesUnchangedAndLandsInTheAlbum(t *testing.T) {
	a := start(t)
	data := randomBytes(2*megabyte + 12345)
	result := a.upload(data, `../../Urlaub "ä".jpg`)
	a.equal(result.body["status"], "created")
	received := a.immich.last()
	a.equal(received.checksum, checksum(data))
	a.equal(received.name, `Urlaub "ä".jpg`)
	a.equal(received.createdAt, "2001-09-09T01:46:40.000Z")
	a.equal(a.immich.album[received.id], true)
	a.equal(a.incoming(), 0)
	a.equal(a.upload(data, "photo.jpg").body["status"], "duplicate")
}

func TestLibraryPhotoThatIsNewInTheAlbumCountsAsUploaded(t *testing.T) {
	a := start(t)
	data := randomBytes(1000)
	a.immich.assets[checksum(data)] = newUUID()
	a.equal(a.upload(data, "a.jpg").body["status"], "created")
}

func TestFinishingTwiceUploadsOnce(t *testing.T) {
	a := start(t)
	a.immich.delay = 50 * time.Millisecond
	url := a.send(randomBytes(1000), "a.jpg")
	var group sync.WaitGroup
	for range 3 {
		group.Go(func() {
			if result := a.call("POST", url+"/finish", nil); result.body["status"] != "created" {
				t.Error(result.body)
			}
		})
	}
	group.Wait()
	a.equal(a.call("POST", url+"/finish", nil).body["status"], "created")
	a.equal(len(a.immich.uploads), 1)
}

func TestImmichOutageKeepsTheFile(t *testing.T) {
	a := start(t)
	url := a.send(randomBytes(1000), "a.jpg")
	a.immich.failNext = 1
	a.equal(a.call("POST", url+"/finish", nil).status, 502)
	a.equal(a.call("POST", url+"/finish", nil).body["status"], "created")
}

func TestUploadContinuesAfterTheConnectionDropped(t *testing.T) {
	a := start(t)
	data := randomBytes(megabyte)
	url := a.create("a.jpg", len(data))
	connection, err := net.Dial("tcp", strings.TrimPrefix(a.url, "http://"))
	a.must(err)
	fmt.Fprintf(connection, "PUT %s?offset=0 HTTP/1.1\r\nHost: x\r\nCookie: %s\r\nContent-Length: %d\r\n\r\n", url, a.cookie, len(data))
	connection.Write(data[:300_000])
	time.Sleep(200 * time.Millisecond)
	connection.Close()
	time.Sleep(200 * time.Millisecond)

	offset := int(a.call("GET", url, nil).body["offset"].(float64))
	if offset <= 0 || offset > 300_000 {
		t.Fatal("offset", offset)
	}
	a.equal(a.call("PUT", url+"?offset=0", data).body["offset"], offset)
	a.equal(a.call("PUT", fmt.Sprintf("%s?offset=%d", url, offset), data[offset:]).status, 200)
	a.equal(a.call("POST", url+"/finish", nil).status, 200)
	a.equal(a.immich.last().checksum, checksum(data))
}

func TestFinishedUploadCannotBeFilledAgain(t *testing.T) {
	a := start(t)
	url := a.send(randomBytes(1000), "a.jpg")
	a.call("POST", url+"/finish", nil)
	a.equal(a.call("PUT", url+"?offset=1000", []byte{}).status, 409)
	a.equal(a.call("PUT", url+"?offset=0", randomBytes(1000)).status, 409)
	a.equal(a.incoming(), 0)
}

func TestLeftoversAreRemoved(t *testing.T) {
	a := start(t)
	first := a.create("a.jpg", 10)
	for range maxOpenPerDevice {
		a.create("a.jpg", 10)
	}
	a.equal(a.call("GET", first, nil).body["error"], "upload_unknown")
	a.equal(a.incoming(), maxOpenPerDevice)

	a.call("POST", "/api/logout", nil)
	a.server.uploads.mutex.Lock()
	for _, upload := range a.server.uploads.open {
		upload.usedAt = time.Now().Add(-2 * time.Minute)
	}
	a.server.uploads.mutex.Unlock()
	a.must(a.server.cleanUp())
	a.equal(a.incoming(), 0)
}

func TestUnusedDevicesExpire(t *testing.T) {
	a := start(t)
	a.must(a.server.cleanUp())
	a.equal(a.call("GET", "/api/session", nil).body["signedIn"], true)
	_, err := a.server.store.db.Exec("UPDATE devices SET last_seen_at = '2020-01-01T00:00:00.000Z'")
	a.must(err)
	a.must(a.server.cleanUp())
	a.equal(a.call("GET", "/api/session", nil).body["signedIn"], false)
}

func TestDeviceSeesExactlyItsOwnUploads(t *testing.T) {
	a := start(t)
	data := randomBytes(5000)
	id := a.upload(data, "a.jpg").body["id"].(string)
	movie := a.upload(randomBytes(3000), "film.MOV")
	a.equal(movie.body["video"], true)
	movieID := movie.body["id"].(string)
	a.upload(data, "a.jpg")

	list := a.call("GET", "/api/photos", nil)
	photos := list.body["photos"].([]any)
	a.equal(list.body["total"], 2)
	a.equal(photos[0].(map[string]any)["id"], id)
	a.equal(photos[1].(map[string]any)["id"], movieID)
	a.equal(photos[1].(map[string]any)["video"], true)

	preview := "/api/photos/" + id + "/preview"
	picture := a.call("GET", preview, nil)
	a.equal(picture.header.Get("Content-Type"), "image/jpeg")
	a.equal(picture.header.Get("Cache-Control"), "private, no-cache")
	a.equal(checksum(picture.raw), checksum(data))
	etag := picture.header.Get("Etag")
	a.equal(a.call("GET", preview, nil, "If-None-Match", etag).status, 304)
	part := a.call("GET", "/api/photos/"+movieID+"/video", nil, "Range", "bytes=10-19")
	a.equal(part.status, 206)
	a.equal(part.header.Get("Content-Range"), "bytes 10-19/3000")
	a.equal(len(part.raw), 10)
	a.equal(a.call("GET", "/api/photos/"+id+"/original", nil).status, 404)

	// Somewhere in the private library, known to nobody here
	private := newUUID()
	a.immich.files[private] = randomBytes(10)
	a.equal(a.call("GET", "/api/photos/"+private+"/preview", nil).status, 404)

	a.cookie = a.signIn()
	a.equal(a.call("GET", "/api/photos", nil).body["total"], 0)
	a.equal(a.call("GET", preview, nil).status, 404)
	a.equal(a.call("GET", preview, nil, "If-None-Match", etag).status, 404)
}

func TestOnlyPicturesAndVideosArePassedOn(t *testing.T) {
	a := start(t)
	id := a.upload(randomBytes(10), "a.jpg").body["id"].(string)
	for _, contentType := range []string{"text/html", "image/svg+xml"} {
		a.immich.mediaType = contentType
		a.equal(a.call("GET", "/api/photos/"+id+"/preview", nil).status, 502)
	}
}

func TestAPIKeyDoesNotFollowRedirectsElsewhere(t *testing.T) {
	leaked := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		leaked = leaked || r.Header.Get("x-api-key") != ""
	}))
	defer elsewhere.Close()
	redirect := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusFound))
	defer redirect.Close()
	_, err := newImmich(Config{ImmichURL: redirect.URL, ImmichAPIKey: "key"}).getInfo()
	if err == nil || leaked {
		t.Fatal("err", err, "leaked", leaked)
	}
}

func TestEarlierUploadsComeInPages(t *testing.T) {
	a := start(t)
	devices, err := a.server.store.listDevices()
	a.must(err)
	var ids []string
	for range 70 {
		ids = append(ids, newUUID())
		a.must(a.server.store.logUpload(&devices[0], "a.jpg", ids[len(ids)-1], "created"))
	}
	first := a.call("GET", "/api/photos", nil).body
	second := a.call("GET", fmt.Sprintf("/api/photos?before=%.0f", first["next"]), nil).body
	a.equal(first["total"], 70)
	a.equal(second["next"], nil)
	var got []string
	for _, photo := range append(first["photos"].([]any), second["photos"].([]any)...) {
		got = append(got, photo.(map[string]any)["id"].(string))
	}
	slices.Reverse(ids)
	a.equal(got, ids)
}

func TestLimitsAreEnforced(t *testing.T) {
	a := start(t)
	create := func(name string, size int) reply {
		return a.call("POST", "/api/uploads", map[string]any{"name": name, "size": size})
	}
	a.equal(create("a.jpg", 6*megabyte).body["error"], "too_large")
	a.equal(create("a.exe", 1).body["error"], "unsupported")
	a.equal(create("a.jpg", -1).status, 400)
	url := a.create("a.jpg", 10)
	a.equal(a.call("PUT", url+"?offset=0", randomBytes(11)).status, 413)
	for _, method := range []string{"GET", "DELETE"} {
		a.equal(a.call(method, url, nil, "Cookie", a.signIn()).status, 404)
	}
	a.equal(a.call("DELETE", url, nil).status, 200)
	a.equal(a.call("GET", url, nil).status, 404)
}

func TestPages(t *testing.T) {
	a := start(t)
	page := a.call("GET", "/", nil)
	a.equal(string(page.raw), `<html lang="de"><title>Fotos &lt;Familie&gt;</title>`)
	if !strings.HasPrefix(page.header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal(page.header)
	}
	a.equal(a.call("GET", "/", nil, "If-None-Match", page.header.Get("Etag")).status, 304)
	a.equal(a.call("GET", "/manifest.webmanifest", nil).body["name"], "Fotos <Familie>")
	a.equal(a.call("GET", "/assets/a-123.js", nil).header.Get("Cache-Control"), "public, max-age=31536000, immutable")
	for _, route := range []string{"/..%2fgo.mod", "/%2e%2e/main.go", "/index.html", "/.gitkeep", "/assets/", "/api/nothing"} {
		a.equal(a.call("GET", route, nil).status, 404)
	}
	a.equal(a.call("POST", "/", nil).status, 405)
}
