package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	infoCacheTime = 5 * time.Minute
	// Someone may be adding the permission right now and expects to see the result.
	infoCacheTimeWithoutView = 10 * time.Second
	// Keeps requests from queueing up while Immich is down.
	infoCacheTimeAfterError = 3 * time.Second
	apiTimeout              = 15 * time.Second
	uploadTimeout           = time.Hour
)

var mediaRoutes = map[string]string{
	"thumbnail": "/thumbnail?size=thumbnail",
	"preview":   "/thumbnail?size=preview",
	"video":     "/video/playback",
}

// immich makes the few API calls we need. The API key never leaves this server.
type immich struct {
	url, apiKey, albumID string
	client               *http.Client

	mutex       sync.Mutex
	info        *immichInfo
	infoErr     error
	infoExpires time.Time
}

type immichInfo struct {
	albumName     string
	images, video map[string]bool
	major         int
	canView       bool
}

func newImmich(config Config) *immich {
	return &immich{
		url:     config.ImmichURL + "/api",
		apiKey:  config.ImmichAPIKey,
		albumID: config.AlbumID,
		client: &http.Client{CheckRedirect: func(request *http.Request, via []*http.Request) error {
			// The API key would be sent along to wherever the redirect points.
			if request.URL.Host != via[0].URL.Host || request.URL.Scheme != via[0].URL.Scheme || len(via) > 3 {
				return errors.New("refused to follow a redirect to " + request.URL.Host)
			}
			return nil
		}},
	}
}

// do sends a request. The caller has to close the body of a successful response.
func (i *immich) do(request *http.Request) (*http.Response, error) {
	route := request.Method + " " + request.URL.Path
	request.Header.Set("x-api-key", i.apiKey)
	response, err := i.client.Do(request)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.Error("Cannot reach Immich", "request", route, "error", err)
		}
		return nil, fail(http.StatusBadGateway, "immich_unreachable")
	}
	if response.StatusCode < 300 {
		return response, nil
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 500))
	switch status := response.StatusCode; {
	case status == http.StatusRequestedRangeNotSatisfiable:
		return nil, fail(status, "invalid_request")
	case status == http.StatusNotFound && strings.HasPrefix(request.URL.Path, "/api/assets/"):
		// Normal for a moment after an upload, until Immich has created the thumbnail.
		return nil, fail(http.StatusNotFound, "not_found")
	}
	slog.Error("Immich refused a request", "request", route, "status", response.StatusCode, "answer", string(body))
	switch {
	case response.StatusCode >= 500:
		return nil, fail(http.StatusBadGateway, "immich_unreachable")
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return nil, fail(http.StatusInternalServerError, "immich_denied")
	}
	return nil, fail(http.StatusUnprocessableEntity, "immich_rejected")
}

func (i *immich) json(request *http.Request, result any) error {
	request.Header.Set("Accept", "application/json")
	response, err := i.do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if err := json.NewDecoder(io.LimitReader(response.Body, 64*megabyte)).Decode(result); err != nil {
		slog.Error("Cannot understand the answer of Immich", "request", request.Method+" "+request.URL.Path, "error", err)
		return fail(http.StatusBadGateway, "immich_unreachable")
	}
	return nil
}

func (i *immich) get(ctx context.Context, route string, result any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, i.url+route, nil)
	if err != nil {
		return err
	}
	return i.json(request, result)
}

// getInfo returns the album name, supported files, version and permissions, cached for a while.
func (i *immich) getInfo() (*immichInfo, error) {
	i.mutex.Lock()
	defer i.mutex.Unlock()
	if time.Now().Before(i.infoExpires) {
		return i.info, i.infoErr
	}
	previous, previousErr := i.info, i.infoErr
	i.info, i.infoErr = i.loadInfo()
	i.logChange(previous, previousErr)
	cacheTime := infoCacheTime
	if i.infoErr != nil {
		cacheTime = infoCacheTimeAfterError
	} else if !i.info.canView {
		cacheTime = infoCacheTimeWithoutView
	}
	i.infoExpires = time.Now().Add(cacheTime)
	return i.info, i.infoErr
}

// logChange tells the operator when Immich becomes usable. What went wrong is in the log already.
func (i *immich) logChange(previous *immichInfo, previousErr error) {
	switch {
	case i.infoErr != nil && previousErr != nil:
	case i.infoErr != nil:
		slog.Error("Immich is not usable. Check IMMICH_URL, IMMICH_API_KEY and IMMICH_ALBUM_ID")
	case previous == nil || previous.canView != i.info.canView:
		slog.Info("Connected to Immich", "album", i.info.albumName)
		if !i.info.canView {
			slog.Warn("The API key lacks asset.view, so nobody can look at their earlier uploads")
		}
	}
}

func (i *immich) loadInfo() (*immichInfo, error) {
	// Not tied to a browser's request, because others wait for the same answer.
	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()
	var album struct{ AlbumName string }
	var types struct{ Image, Video []string }
	var version struct{ Major int }
	var key struct{ Permissions []string }
	if err := i.get(ctx, "/albums/"+i.albumID, &album); err != nil {
		return nil, err
	}
	if err := i.get(ctx, "/server/media-types", &types); err != nil {
		return nil, err
	}
	if err := i.get(ctx, "/server/version", &version); err != nil {
		return nil, err
	}
	// Older versions do not know this route. Uploading works all the same.
	_ = i.get(ctx, "/api-keys/me", &key)
	set := func(extensions []string) map[string]bool {
		result := map[string]bool{}
		for _, extension := range extensions {
			result[extension] = true
		}
		return result
	}
	return &immichInfo{
		albumName: album.AlbumName,
		images:    set(types.Image),
		video:     set(types.Video),
		major:     version.Major,
		canView:   slices.Contains(key.Permissions, "all") || slices.Contains(key.Permissions, "asset.view"),
	}, nil
}

func extension(fileName string) string { return strings.ToLower(path.Ext(fileName)) }

func (info *immichInfo) supports(fileName string) bool {
	return info.images[extension(fileName)] || info.isVideo(fileName)
}

func (info *immichInfo) isVideo(fileName string) bool { return info.video[extension(fileName)] }

// media requests a thumbnail, preview or video.
func (i *immich) media(ctx context.Context, assetID, kind, byteRange string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, i.url+"/assets/"+assetID+mediaRoutes[kind], nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept-Encoding", "identity")
	if byteRange != "" {
		request.Header.Set("Range", byteRange)
	}
	return i.do(request)
}

// addToAlbum uploads a file and puts it into the album. Safe to repeat: Immich recognises duplicates.
func (i *immich) addToAlbum(filePath, fileName string, modifiedAt time.Time) (assetID, status string, err error) {
	info, err := i.getInfo()
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadTimeout)
	defer cancel()

	file, err := os.Open(filePath)
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return "", "", err
	}

	// The form around the file is built in memory, the file itself is streamed.
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	date := modifiedAt.UTC().Format(timeFormat)
	fields := [][2]string{{"fileCreatedAt", date}, {"fileModifiedAt", date}, {"filename", fileName}}
	if info.major < 3 {
		fields = append(fields,
			[2]string{"deviceAssetId", fileName + "-" + strconv.FormatInt(modifiedAt.UnixMilli(), 10)},
			[2]string{"deviceId", "ImmichUpload"})
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return "", "", err
		}
	}
	if _, err := writer.CreateFormFile("assetData", fileName); err != nil {
		return "", "", err
	}
	head := form.Len()
	if err := writer.Close(); err != nil {
		return "", "", err
	}
	body := io.MultiReader(bytes.NewReader(form.Bytes()[:head]), file, bytes.NewReader(form.Bytes()[head:]))
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, i.url+"/assets", body)
	if err != nil {
		return "", "", err
	}
	request.ContentLength = int64(form.Len()) + stat.Size()
	request.Header.Set("Content-Type", writer.FormDataContentType())
	var asset struct{ ID string }
	if err := i.json(request, &asset); err != nil {
		return "", "", err
	}
	if !uuidPattern.MatchString(asset.ID) {
		slog.Error("Immich did not return the ID of the uploaded file", "answer", asset.ID)
		return "", "", fail(http.StatusBadGateway, "immich_unreachable")
	}

	ids, _ := json.Marshal(map[string][]string{"ids": {asset.ID}})
	request, err = http.NewRequestWithContext(ctx, http.MethodPut, i.url+"/albums/"+i.albumID+"/assets", bytes.NewReader(ids))
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Content-Type", "application/json")
	var results []struct {
		Success bool
		Error   string
	}
	if err := i.json(request, &results); err != nil {
		return "", "", err
	}
	// "duplicate" only if the photo was in this album already. A photo that was
	// in the library but not in the album is new from the family's point of view.
	switch {
	case len(results) == 1 && results[0].Success:
		return asset.ID, "created", nil
	case len(results) == 1 && results[0].Error == "duplicate":
		return asset.ID, "duplicate", nil
	}
	slog.Error("Immich did not add the file to the album", "asset", asset.ID, "answer", results)
	return "", "", fail(http.StatusInternalServerError, "immich_denied")
}
