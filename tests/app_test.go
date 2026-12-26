// Package tests checks the app from the outside, through its HTTP API and a simulated Immich.
package tests

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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

	"github.com/GIT-DMU/ImmichUpload/src/app"
)

const (
	testPassword     = "correct horse"
	megabyte         = 1 << 20
	maxOpenPerDevice = 20
)

// logs collects what all tests write to the log.
var logs safeBuffer

type safeBuffer struct {
	mutex sync.Mutex
	text  strings.Builder
}

func (b *safeBuffer) Write(data []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.text.Write(data)
}

// find returns the lines that contain all the parts.
func (b *safeBuffer) find(parts ...string) (found []string) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	for line := range strings.Lines(b.text.String()) {
		if !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(line, part) }) {
			found = append(found, line)
		}
	}
	return found
}

func init() {
	app.SilenceTimeout = 2 * time.Second
	app.ProofLifetime = 3 * time.Second // most tests are faster
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
}

var testLanguages = []string{"de", "en"}

type testApp struct {
	*testing.T
	env    map[string]string
	server *app.Server
	url    string
	stop   func()
	immich *mockImmich
	dir    string
	cookie string

	mutex sync.Mutex
	keys  map[string]*ecdsa.PrivateKey // by cookie
	open  map[string]passes
}

type passes struct{ api, media string }

type reply struct {
	status int
	header http.Header
	raw    []byte
	body   map[string]any
}

// start runs the app with a signed-in device. settings are pairs of names and values.
func start(t *testing.T, settings ...string) *testApp {
	t.Parallel()
	a := &testApp{T: t, immich: newMockImmich(t), dir: t.TempDir(), keys: map[string]*ecdsa.PrivateKey{}, open: map[string]passes{}}
	a.env = map[string]string{
		"IMMICH_URL": a.immich.URL + "/api/", "IMMICH_API_KEY": "key", "IMMICH_ALBUM_ID": testAlbum,
		"UPLOAD_PASSWORD": testPassword, "APP_TITLE": "Fotos <Familie>", "TRUST_PROXY": "true",
		"APP_LANGUAGE": "DE", "MAX_FILE_SIZE_MB": "5", "CHUNK_SIZE_MB": "1", "DATA_DIR": a.dir,
	}
	for i := 0; i < len(settings); i += 2 {
		a.env[settings[i]] = settings[i+1]
	}
	a.run()
	t.Cleanup(func() { a.stop() })
	a.cookie = a.signIn()
	return a
}

func (a *testApp) run() {
	a.Helper()
	config, err := app.LoadConfig(func(name string) string { return a.env[name] }, testLanguages)
	a.must(err)
	a.server, err = app.New(config, fstest.MapFS{
		"index.html":      {Data: []byte(`<html lang="{{language}}"><title>{{title}}</title>`)},
		"assets/a-123.js": {Data: []byte("1")},
		".gitkeep":        {},
	})
	a.must(err)
	server := httptest.NewServer(a.server)
	a.url = server.URL
	a.stop = func() { server.Close(); a.server.Close() }
}

// restart runs the app again with the same data and the given password.
func (a *testApp) restart(password string) {
	a.Helper()
	a.stop()
	a.env["UPLOAD_PASSWORD"] = password
	a.run()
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

// call sends a request like the page does: with the passes of the device, and with new ones if they
// are not valid any more. A cookie from another device can be given as a header.
func (a *testApp) call(method, route string, body any, headers ...string) reply {
	a.Helper()
	cookie := a.cookieIn(headers)
	open := a.passesOf(cookie)
	result := a.send(method, route, body, append([]string{"Authorization", "Bearer " + open.api, "Cookie", cookie + "; " + open.media}, headers...)...)
	if result.status != 401 || a.keys[cookie] == nil || route == "/api/login" {
		return result
	}
	a.session("Cookie", cookie)
	open = a.passesOf(cookie)
	return a.send(method, route, body, append(headers, "Authorization", "Bearer "+open.api, "Cookie", cookie+"; "+open.media)...)
}

func (a *testApp) passesOf(cookie string) passes {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	return a.open[cookie]
}

func (a *testApp) cookieIn(headers []string) string {
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Cookie" {
			return headers[i+1]
		}
	}
	return a.cookie
}

// send sends a request exactly as given.
func (a *testApp) send(method, route string, body any, headers ...string) reply {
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

// session proves that the device has its key. The result is what the page gets to know.
func (a *testApp) session(headers ...string) reply {
	a.Helper()
	cookie := a.cookieIn(headers)
	headers = append([]string{"Cookie", cookie}, headers...)
	result := a.send("GET", "/api/session", nil, headers...)
	a.equal(result.status, 200)
	if result.body["challenge"] == nil {
		return result
	}
	result = a.prove(a.keys[cookie], result.body["challenge"].(string), headers...)
	if result.status == 200 {
		media := ""
		for _, set := range result.header.Values("Set-Cookie") {
			if strings.Contains(set, "immichupload_media=") {
				media, _, _ = strings.Cut(set, ";")
			}
		}
		a.mutex.Lock()
		a.open[cookie] = passes{result.body["pass"].(string), media}
		a.mutex.Unlock()
	}
	return result
}

func (a *testApp) prove(key *ecdsa.PrivateKey, challenge string, headers ...string) reply {
	a.Helper()
	hash := sha256.Sum256([]byte(challenge))
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	a.must(err)
	signature := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	return a.send("POST", "/api/session", map[string]any{"challenge": challenge, "signature": signature}, headers...)
}

func newKey() *ecdsa.PrivateKey {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return key
}

func (a *testApp) login(password, ip string, headers ...string) reply {
	a.Helper()
	return a.loginAs(" Oma ", password, append([]string{"X-Forwarded-For", ip}, headers...)...)
}

func (a *testApp) loginAs(name, password string, headers ...string) reply {
	a.Helper()
	key := newKey()
	publicKey, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	a.must(err)
	result := a.send("POST", "/api/login", map[string]any{"name": name, "password": password, "publicKey": publicKey}, headers...)
	if result.status == 200 {
		a.keys[deviceCookie(result)] = key
	}
	return result
}

// pass returns a new pass for requests that are not sent with call.
func (a *testApp) pass() string { return a.session().body["pass"].(string) }

func deviceCookie(login reply) string {
	cookies := login.header.Values("Set-Cookie")
	return strings.Split(cookies[len(cookies)-1], ";")[0]
}

func (a *testApp) signIn() string {
	a.Helper()
	result := a.login(a.env["UPLOAD_PASSWORD"], "10.0.0.1")
	a.equal(result.status, 200)
	cookie := deviceCookie(result)
	a.equal(a.session("Cookie", cookie).body["signedIn"], true)
	return cookie
}

func (a *testApp) create(name string, size int) string {
	a.Helper()
	result := a.call("POST", "/api/uploads", map[string]any{"name": name, "size": size, "lastModified": 1e12})
	a.equal(result.status, 200)
	return "/api/uploads/" + result.body["id"].(string)
}

func (a *testApp) sendFile(data []byte, name string) string {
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
	return a.call("POST", a.sendFile(data, name)+"/finish", nil)
}

func (a *testApp) incoming() int {
	entries, err := os.ReadDir(filepath.Join(a.dir, "incoming"))
	a.must(err)
	return len(entries)
}

func TestConfigReportsEveryProblem(t *testing.T) {
	env := map[string]string{"UPLOAD_PASSWORD": "short", "CHUNK_SIZE_MB": "x", "APP_LANGUAGE": "fr"}
	_, err := app.LoadConfig(func(name string) string { return env[name] }, testLanguages)
	for _, name := range []string{"IMMICH_URL", "IMMICH_API_KEY", "IMMICH_ALBUM_ID", "UPLOAD_PASSWORD", "CHUNK_SIZE_MB", `"fr" is not supported, available: de, en`} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not mentioned in: %v", name, err)
		}
	}
	env = map[string]string{"IMMICH_API_KEY": "secret\nkey"}
	if _, err = app.LoadConfig(func(name string) string { return env[name] }, testLanguages); strings.Contains(err.Error(), "secret") {
		t.Error("the API key must not be printed")
	}
}

func TestLanguageDefaultsToEnglish(t *testing.T) {
	env := map[string]string{
		"IMMICH_URL": "http://immich", "IMMICH_API_KEY": "key", "IMMICH_ALBUM_ID": testAlbum, "UPLOAD_PASSWORD": testPassword,
	}
	config, err := app.LoadConfig(func(name string) string { return env[name] }, testLanguages)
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
	session := a.session("Cookie", value)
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
	a.equal(strings.HasPrefix(cookies[0], "immichupload_device=;"), true)
	a.equal(strings.HasPrefix(cookies[1], "__Host-immichupload_device="), true)
}

func TestEverythingNeedsAValidDevice(t *testing.T) {
	a := start(t)
	id := a.upload([]byte("x"), "a.jpg").body["id"].(string)
	for _, cookie := range []string{"", "immichupload_device=" + strings.Repeat("a", 43)} {
		for _, route := range []string{"GET /api/photos", "GET /api/photos/" + id + "/preview", "PUT /api/photos/" + id + "/favorite", "POST /api/uploads", "PUT /api/uploads/" + id} {
			method, path, _ := strings.Cut(route, " ")
			a.equal(a.call(method, path, nil, "Cookie", cookie).status, 401)
		}
	}
}

func TestRevokingAndSigningOut(t *testing.T) {
	a := start(t)
	result := a.call("POST", "/api/logout", nil)
	a.equal(result.header.Get("Clear-Site-Data"), `"cache"`)
	a.equal(a.session().body["signedIn"], false)

	a.cookie = a.signIn()
	var out strings.Builder
	a.must(app.RunCommand(func(name string) string { return a.env[name] }, []string{"revoke-all"}, &out))
	a.equal(out.String(), "1 device(s) signed out.\n")
	a.equal(a.session().body["signedIn"], false)
}

func TestNewPasswordSignsEveryoneOut(t *testing.T) {
	a := start(t)
	a.equal(a.upload([]byte("photo"), "a.jpg").status, 200)
	total := func(cookie string) any { return a.call("GET", "/api/photos", nil, "Cookie", cookie).body["total"] }
	other := a.signIn()
	a.restart(testPassword)
	a.equal(total(a.cookie), 1)
	a.equal(total(other), 0)

	a.restart("something new")
	for _, cookie := range []string{a.cookie, other} {
		a.equal(a.call("GET", "/api/photos", nil, "Cookie", cookie).status, 401)
	}
	a.equal(a.session().body, map[string]any{"signedIn": false, "passwordChanged": true, "name": "Oma"})
	a.equal(a.session("Cookie", "").body, map[string]any{"signedIn": false})
	a.equal(a.login(testPassword, "10.0.0.2").status, 401)

	signIn := func(name, cookie string) string {
		result := a.loginAs(name, a.env["UPLOAD_PASSWORD"], "Cookie", cookie)
		a.equal(result.status, 200)
		return deviceCookie(result)
	}
	// The same browser and name get their uploads back, but only once and nobody else does.
	a.equal(total(signIn("Oma", "")), 0)
	a.equal(total(signIn("Oma", other)), 0)
	again := signIn("Oma", a.cookie)
	a.equal(total(again), 1)
	a.equal(total(signIn("Oma", a.cookie)), 0)
	a.restart("something new")
	a.equal(total(again), 1)

	a.restart("yet another one")
	a.equal(a.call("GET", "/api/photos", nil, "Cookie", again).status, 401)
	a.equal(total(signIn("Opa", again)), 0)
	a.equal(total(signIn("Oma", again)), 0)
}

func TestCopiedCookieIsUselessWithoutTheKey(t *testing.T) {
	a := start(t)
	photo := "/api/photos/" + a.upload([]byte("x"), "a.jpg").body["id"].(string) + "/preview"
	for _, route := range []string{"GET /api/photos", "GET " + photo, "POST /api/uploads", "POST /api/logout"} {
		method, path, _ := strings.Cut(route, " ")
		a.equal(a.send(method, path, nil, "Cookie", a.cookie).status, 401)
	}

	challenge := a.send("GET", "/api/session", nil, "Cookie", a.cookie).body["challenge"].(string)
	thief := newUUID()
	a.equal(a.prove(newKey(), challenge, "Cookie", a.cookie, "X-Forwarded-For", thief).status, 401)
	a.equal(len(logs.find("level=WARN", "without the right key", "name=Oma", thief)), 1)
	a.equal(a.prove(a.keys[a.cookie], challenge, "Cookie", a.cookie).status, 200)

	// A challenge of another device, a pass or an invented text do not count, even with the right key.
	other := a.signIn()
	foreign := a.send("GET", "/api/session", nil, "Cookie", other).body["challenge"].(string)
	for _, text := range []string{foreign, a.pass(), "", "challenge.x.99999999999999.x"} {
		a.equal(a.prove(a.keys[a.cookie], text, "Cookie", a.cookie).status, 401)
	}

	// Every pass is only good for its purpose.
	open := a.open[a.cookie]
	_, media, _ := strings.Cut(open.media, "=")
	a.equal(a.send("GET", "/api/photos", nil, "Authorization", "Bearer "+open.api).status, 200)
	a.equal(a.send("GET", "/api/photos", nil, "Authorization", "Bearer "+media).status, 401)
	a.equal(a.send("GET", photo, nil, "Cookie", open.media).status, 200)
	a.equal(a.send("GET", photo, nil, "Cookie", "immichupload_media="+open.api).status, 401)
	a.equal(a.send("GET", photo, nil, "Cookie", a.open[other].media).status, 404)
}

func TestPassesExpire(t *testing.T) {
	a := start(t)
	photo := "/api/photos/" + a.upload([]byte("x"), "a.jpg").body["id"].(string) + "/preview"
	a.session()
	open := a.open[a.cookie]
	time.Sleep(app.ProofLifetime + 10*time.Millisecond)
	a.equal(a.send("GET", "/api/photos", nil, "Authorization", "Bearer "+open.api).status, 401)
	a.equal(a.send("GET", photo, nil, "Cookie", open.media).status, 401)
	a.equal(a.call("GET", "/api/photos", nil).status, 200)
}

func TestSigningInNeedsAKey(t *testing.T) {
	a := start(t)
	weak, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	weakKey, _ := x509.MarshalPKIXPublicKey(&weak.PublicKey)
	client := newUUID()
	for _, key := range [][]byte{nil, []byte("x"), weakKey} {
		a.equal(a.send("POST", "/api/login", map[string]any{"name": "Oma", "password": testPassword, "publicKey": key}, "X-Forwarded-For", client).status, 400)
	}
	a.equal(len(logs.find("level=WARN", "invalid request", "POST /api/login", client)), 1)
}

func TestDevicesFromBeforeKeysSignInOnceMore(t *testing.T) {
	a := start(t)
	a.upload([]byte("x"), "a.jpg")
	a.stop()
	db, err := sql.Open("sqlite", filepath.Join(a.dir, "immichupload.db"))
	a.must(err)
	_, err = db.Exec("ALTER TABLE devices DROP COLUMN public_key; ALTER TABLE devices DROP COLUMN previous_hash")
	a.must(err)
	a.must(db.Close())
	a.run()
	a.equal(a.session().status, 401)
	again := a.loginAs("Oma", testPassword, "Cookie", a.cookie)
	a.equal(again.status, 200)
	a.equal(a.call("GET", "/api/photos", nil, "Cookie", deviceCookie(again)).body["total"], 1)
	a.equal(a.session().body, map[string]any{"signedIn": false})
}

func TestVersionCanBeHidden(t *testing.T) {
	a := start(t)
	a.equal(a.session().body["version"], "dev")
	a.equal(a.session("Cookie", "").body["version"], nil)
	a.stop()
	a.env["SHOW_VERSION"] = "false"
	a.run()
	a.equal(a.session().body["signedIn"], true)
	a.equal(a.session().body["version"], nil)
}

func TestLostSignInAnswerKeepsTheUploads(t *testing.T) {
	a := start(t)
	a.upload([]byte("x"), "a.jpg")
	signIn := func(cookie string) string {
		result := a.loginAs("Oma", a.env["UPLOAD_PASSWORD"], "Cookie", cookie)
		a.equal(result.status, 200)
		return deviceCookie(result)
	}
	total := func(cookie string) any { return a.call("GET", "/api/photos", nil, "Cookie", cookie).body["total"] }
	for _, password := range []string{testPassword, "something new"} {
		a.restart(password)
		signIn(a.cookie) // the answer never arrives
		signIn(a.cookie)
		again := signIn(a.cookie)
		a.equal(total(again), 1)
		// From now on the old cookie is worth nothing.
		a.equal(total(signIn(a.cookie)), 0)
		a.equal(total(again), 1)
		a.cookie = again
	}
}

func TestUploadThatEndsAfterSigningInAgainIsKept(t *testing.T) {
	a := start(t)
	a.immich.delay = 300 * time.Millisecond
	url, pass := a.sendFile([]byte("x"), "a.jpg"), a.pass()
	done := make(chan int)
	go func() { done <- a.send("POST", url+"/finish", nil, "Authorization", "Bearer "+pass).status }()
	time.Sleep(100 * time.Millisecond)
	again := deviceCookie(a.loginAs("Oma", testPassword, "Cookie", a.cookie))
	a.equal(<-done, 200)
	a.equal(a.call("GET", "/api/photos", nil, "Cookie", again).body["total"], 1)
}

func TestAttackDoesNotLockOutKnownDevices(t *testing.T) {
	a := start(t)
	for i := range 200 {
		a.equal(a.login("wrong", fmt.Sprintf("10.5.%d.%d", i/10, i)).status, 401)
	}
	a.equal(a.login(testPassword, "10.6.0.1").status, 429)
	a.restart(testPassword)
	for i := range 200 {
		a.equal(a.login("wrong", fmt.Sprintf("10.5.%d.%d", i/10, i)).status, 401)
	}
	a.equal(a.login(testPassword, "10.6.0.1", "Cookie", "immichupload_device="+strings.Repeat("a", 43)).status, 429)
	a.equal(a.login(testPassword, "10.6.0.1", "Cookie", a.cookie).status, 200)

	// A known device has its own limit, no matter where it is.
	a.cookie = deviceCookie(a.loginAs("Oma", testPassword, "Cookie", a.cookie))
	for i := range 10 {
		a.equal(a.login("wrong", fmt.Sprintf("10.7.%d.1", i), "Cookie", a.cookie).status, 401)
	}
	a.equal(a.login(testPassword, "10.8.0.1", "Cookie", a.cookie).status, 429)
}

func TestStrangersCannotFillTheLog(t *testing.T) {
	a := start(t)
	origin := "https://" + newUUID() + "."
	for range 20 {
		a.equal(a.send("POST", "/api/login", nil, "Origin", origin+strings.Repeat("x", 20_000)).status, 403)
	}
	lines := logs.find(origin)
	a.equal(len(lines), 1)
	a.equal(len(lines[0]) < 500, true)
}

func TestPlainCookieDoesNotCountOverHTTPS(t *testing.T) {
	a := start(t)
	a.equal(a.session().body["signedIn"], true)
	planted := a.session("X-Forwarded-Proto", "https")
	a.equal(planted.body, map[string]any{"signedIn": false})
	a.equal(planted.header.Get("Set-Cookie"), "")
	id := a.upload([]byte("x"), "a.jpg").body["id"].(string)
	a.equal(a.call("GET", "/api/photos/"+id+"/preview", nil).status, 200)
	a.equal(a.call("GET", "/api/photos/"+id+"/preview", nil, "X-Forwarded-Proto", "https").status, 401)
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
					time.Sleep(app.SilenceTimeout / 4)
					if _, err := connection.Write([]byte("x")); err != nil {
						return
					}
				}
			}()
			connection.SetReadDeadline(time.Now().Add(3 * app.SilenceTimeout))
			if _, err := io.Copy(io.Discard, connection); err != nil && strings.Contains(err.Error(), "timeout") {
				t.Fatal("still open")
			}
		})
	}
}

func TestBusyUploadsAreLimited(t *testing.T) {
	a := start(t)
	for range maxOpenPerDevice {
		connection, err := net.Dial("tcp", strings.TrimPrefix(a.url, "http://"))
		a.must(err)
		defer connection.Close()
		fmt.Fprintf(connection, "PUT %s?offset=0 HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: 10\r\n\r\nhalf", a.create("a.jpg", 10), a.pass())
		a.waitForHalf()
	}
	a.equal(a.call("POST", "/api/uploads", map[string]any{"name": "b.jpg", "size": 10}).body["error"], "busy")
	a.equal(a.incoming(), maxOpenPerDevice)
}

// waitForHalf waits until the first bytes of every open upload have arrived.
func (a *testApp) waitForHalf() {
	a.Helper()
	files, err := filepath.Glob(filepath.Join(a.dir, "incoming", "*"))
	a.must(err)
	for _, file := range files {
		for deadline := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
			if info, err := os.Stat(file); err == nil && info.Size() > 0 {
				break
			}
			if time.Now().After(deadline) {
				a.Fatal("nothing arrived")
			}
		}
	}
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
	limiter, now := app.NewLoginLimiter(), time.Now()
	for i := range 10 {
		if limiter.Attempt(fmt.Sprintf("2001:db8:0:1::%x", i+1), false, now) != 0 {
			t.Fatal("blocked too early")
		}
	}
	if limiter.Attempt("2001:db8:0:1:ffff::1", false, now) == 0 {
		t.Fatal("the same /64 has to be blocked")
	}
	for i := range 190 {
		if limiter.Attempt(fmt.Sprintf("10.0.%d.1", i), false, now) != 0 {
			t.Fatal("blocked too early")
		}
	}
	for i := range 1000 {
		if limiter.Attempt(fmt.Sprintf("2001:db8:1:%x::1", i), false, now) == 0 {
			t.Fatal("the total has to be capped")
		}
	}
	if limiter.Len() > 200 {
		t.Fatal("blocked attempts must not use memory")
	}
	if limiter.Attempt("192.0.2.1", false, now.Add(15*time.Minute)) != 0 {
		t.Fatal("the block has to end")
	}
}

func TestLimiterIgnoresPorts(t *testing.T) {
	limiter, now := app.NewLoginLimiter(), time.Now()
	for i := range 10 {
		limiter.Attempt(fmt.Sprintf("192.0.2.7:%d", 1000+i), false, now)
		limiter.Attempt(fmt.Sprintf("[2001:db8::1]:%d", 1000+i), false, now)
	}
	if limiter.Attempt("192.0.2.7", false, now) == 0 || limiter.Attempt("2001:db8::2", false, now) == 0 {
		t.Fatal("the port must not matter")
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
	url := a.sendFile(randomBytes(1000), "a.jpg")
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
	url := a.sendFile(randomBytes(1000), "a.jpg")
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
	fmt.Fprintf(connection, "PUT %s?offset=0 HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\n\r\n", url, a.pass(), len(data))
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
	url := a.sendFile(randomBytes(1000), "a.jpg")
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
	a.must(a.server.CleanUp(time.Now()))
	a.equal(a.incoming(), maxOpenPerDevice)
	a.must(a.server.CleanUp(time.Now().Add(2 * time.Minute)))
	a.equal(a.incoming(), 0)
}

func TestUnusedDevicesExpire(t *testing.T) {
	a := start(t)
	day := 24 * time.Hour
	a.must(a.server.CleanUp(time.Now().Add(399 * day)))
	a.equal(a.session().body["signedIn"], true)
	a.must(a.server.CleanUp(time.Now().Add(401 * day)))
	a.equal(a.session().body["signedIn"], false)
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
	a := start(t, "IMMICH_URL", redirect.URL)
	a.equal(a.call("POST", "/api/uploads", map[string]any{"name": "a.jpg", "size": 1}).status, 502)
	a.equal(leaked, false)
}

func TestEarlierUploadsComeInPages(t *testing.T) {
	a := start(t)
	var ids []string
	for range 70 {
		ids = append(ids, a.upload(randomBytes(10), "a.jpg").body["id"].(string))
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

func TestFavorites(t *testing.T) {
	a := start(t)
	var ids []string
	for range 63 {
		ids = append(ids, a.upload(randomBytes(10), "a.jpg").body["id"].(string))
	}
	list := func(query string) (reply, []string) {
		result := a.call("GET", "/api/photos"+query, nil)
		var got []string
		for _, entry := range result.body["photos"].([]any) {
			photo := entry.(map[string]any)
			got = append(got, photo["id"].(string))
			a.equal(photo["favorite"], slices.Contains(ids, photo["id"].(string)) && query != "")
		}
		return result, got
	}
	list("")
	for _, id := range ids {
		a.equal(a.call("PUT", "/api/photos/"+id+"/favorite", nil).status, 200)
		a.equal(a.call("PUT", "/api/photos/"+id+"/favorite", nil).body["favorite"], true) // twice changes nothing
	}
	first, got := list("?favorites=true")
	a.equal(first.body["total"], 63)
	second, rest := list(fmt.Sprintf("?favorites=true&before=%.0f", first.body["next"]))
	a.equal(second.body["next"], nil)
	want := slices.Clone(ids)
	slices.Reverse(want)
	a.equal(append(got, rest...), want)

	for _, id := range ids[1:] {
		a.equal(a.call("DELETE", "/api/photos/"+id+"/favorite", nil).body["favorite"], false)
	}
	_, got = list("?favorites=true")
	a.equal(got, ids[:1])

	// Hearts stay after a new password, and nobody else can see or change them.
	a.restart("something new")
	again := deviceCookie(a.loginAs("Oma", "something new", "Cookie", a.cookie))
	a.cookie = again
	_, got = list("?favorites=true")
	a.equal(got, ids[:1])
	a.cookie = a.signIn()
	a.equal(a.call("DELETE", "/api/photos/"+ids[0]+"/favorite", nil).status, 404)
	a.equal(a.call("PUT", "/api/photos/"+newUUID()+"/favorite", nil).status, 404)
	a.equal(a.call("GET", "/api/photos?favorites=true", nil).body["total"], 0)
}

func TestPhotoUploadedAgainKeepsItsHeart(t *testing.T) {
	a := start(t)
	first := a.upload([]byte("x"), "a.jpg").body
	a.equal(first["favorite"], false)
	a.equal(a.call("PUT", "/api/photos/"+first["id"].(string)+"/favorite", nil).status, 200)
	a.equal(a.upload([]byte("x"), "a.jpg").body["favorite"], true)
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

func TestLogTellsWhatHappened(t *testing.T) {
	a := start(t)
	id := newUUID() // the log is shared by all tests
	a.upload(randomBytes(1000), id+"-ok.jpg")
	a.equal(len(logs.find("level=INFO", "Uploaded", "name=Oma", id+"-ok.jpg", "result=created")), 1)

	a.immich.failNext = 1
	a.equal(a.upload(randomBytes(1000), id+"-failure.jpg").status, 502)
	a.equal(len(logs.find("level=ERROR", "Upload failed", id+"-failure.jpg", "immich_unreachable")), 1)

	a.equal(a.call("POST", "/api/uploads", map[string]any{"name": id + "\nline.exe", "size": 1}).body["error"], "unsupported")
	a.equal(len(logs.find("Upload refused", "reason=unsupported", id+`\nline.exe`)), 1)
	a.equal(a.call("POST", "/api/uploads", map[string]any{"name": "a.jpg", "size": 0}).body["error"], "empty")

	for range 15 {
		a.login("wrong", id)
	}
	a.equal(len(logs.find("Wrong password", "client="+id)), 10)
	a.equal(len(logs.find("blocked for this client", "client="+id)), 1)
	a.equal(len(logs.find(testPassword)), 0)
}

func TestDiskProblemsAreLogged(t *testing.T) {
	a := start(t)
	url := a.create("a.jpg", 10)
	incoming := filepath.Join(a.dir, "incoming")
	a.must(os.RemoveAll(incoming))
	a.equal(a.call("PUT", url+"?offset=0", randomBytes(10)).body["error"], "server_error")
	a.equal(len(logs.find("level=ERROR", "Unexpected error", "PUT "+url)), 1)
}

func TestPages(t *testing.T) {
	a := start(t)
	page := a.call("GET", "/", nil)
	a.equal(string(page.raw), `<html lang="de"><title>Fotos &lt;Familie&gt;</title>`)
	if !strings.HasPrefix(page.header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal(page.header)
	}
	a.equal(a.call("GET", "/", nil, "If-None-Match", page.header.Get("Etag")).status, 304)
	a.equal(len(a.call("GET", "/api/session", nil).header.Get("X-App-Version")), 16)
	a.equal(a.call("GET", "/manifest.webmanifest", nil).body["name"], "Fotos <Familie>")
	a.equal(a.call("GET", "/assets/a-123.js", nil).header.Get("Cache-Control"), "public, max-age=31536000, immutable")
	for _, route := range []string{"/..%2fgo.mod", "/%2e%2e/embed.go", "/index.html", "/.gitkeep", "/assets/", "/api/nothing"} {
		a.equal(a.call("GET", route, nil).status, 404)
	}
	a.equal(a.call("POST", "/", nil).status, 405)
}
