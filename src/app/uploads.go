package app

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// The page sends three files at a time. More than that are leftovers of a closed page.
	maxOpenPerDevice = 20
	uploadExpires    = 6 * time.Hour
	keepFree         = 1 << 30
)

// uploads receives files in chunks, so that they survive a lost connection and reverse proxies
// with a request size limit. Finished files go to Immich and are deleted here.
type uploads struct {
	dir                    string
	maxFileSize, chunkSize int64
	immich                 *immich
	store                  *store

	mutex sync.Mutex
	open  map[string]*upload
	// Space for the chunks that are arriving right now
	arriving int64
}

type upload struct {
	id, path, fileName string
	device             *device
	size               int64
	modifiedAt         time.Time

	// Guarded by uploads.mutex
	offset    int64
	receiving bool
	finishing chan struct{} // closed when the attempt is over
	result    *uploadResult
	err       error
	usedAt    time.Time
}

type uploadResult struct {
	Status string `json:"status"`
	ID     string `json:"id"`
	Video  bool   `json:"video"`
	// A photo that was uploaded before may have a heart already
	Favorite bool `json:"favorite"`
}

type uploadOffset struct {
	ID     string `json:"id,omitempty"`
	Offset int64  `json:"offset"`
}

func newUploads(config Config, immich *immich, store *store) (*uploads, error) {
	dir := filepath.Join(config.DataDir, "incoming")
	// Unfinished uploads are only known in memory, so leftovers are useless after a restart.
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &uploads{
		dir: dir, maxFileSize: config.MaxFileSize, chunkSize: config.ChunkSize,
		immich: immich, store: store, open: map[string]*upload{},
	}, nil
}

func (u *upload) busy() bool { return u.receiving || u.finishing != nil }

// get finds an upload of a device. The mutex must be held.
func (u *uploads) get(d *device, id string) (*upload, error) {
	found := u.open[id]
	if found == nil || found.device.ID != d.ID {
		return nil, fail(http.StatusNotFound, "upload_unknown")
	}
	found.usedAt = time.Now()
	return found, nil
}

// checkSpace returns an error if a file of this size would leave too little free space.
func (u *uploads) checkSpace(size int64) error {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	return u.hasSpace(size)
}

// hasSpace needs the mutex to be held.
func (u *uploads) hasSpace(size int64) error {
	free, err := freeSpace(u.dir)
	if err != nil {
		return fmt.Errorf("free space in %s: %w", u.dir, err)
	}
	if free-u.arriving-size < keepFree {
		slog.Error("Not enough free space, 1 GB always stays free", "folder", u.dir, "free", free, "needed", size)
		return fail(http.StatusInsufficientStorage, "storage_full")
	}
	return nil
}

// reserve is checkSpace for a chunk that is about to arrive. It has to be released afterwards.
func (u *uploads) reserve(size int64) error {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	if err := u.hasSpace(size); err != nil {
		return err
	}
	u.arriving += size
	return nil
}

func (u *uploads) release(size int64) {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	u.arriving -= size
}

func (u *uploads) create(d *device, name string, size, lastModified int64) (*uploadOffset, error) {
	fileName := cleanFileName(name)
	if size == 0 {
		return nil, fail(http.StatusBadRequest, "empty")
	}
	if fileName == "" || size < 0 {
		return nil, fail(http.StatusBadRequest, "invalid_request")
	}
	if size > u.maxFileSize {
		return nil, fail(http.StatusRequestEntityTooLarge, "too_large")
	}
	info, err := u.immich.getInfo()
	if err != nil {
		return nil, err
	}
	if !info.supports(fileName) {
		return nil, fail(http.StatusUnsupportedMediaType, "unsupported")
	}
	// Only a first check. Space is not reserved, or a device could block it without sending anything.
	if err := u.checkSpace(size); err != nil {
		return nil, err
	}

	modifiedAt := time.UnixMilli(lastModified)
	if lastModified == 0 || modifiedAt.Year() < 1 || modifiedAt.Year() > 9999 {
		modifiedAt = time.Now()
	}
	id := newUUID()
	created := &upload{
		id: id, path: filepath.Join(u.dir, id), fileName: fileName,
		device: d, size: size, modifiedAt: modifiedAt, usedAt: time.Now(),
	}
	u.mutex.Lock()
	defer u.mutex.Unlock()
	if !u.makeRoom(d) {
		return nil, fail(http.StatusTooManyRequests, "busy")
	}
	if err := os.WriteFile(created.path, nil, 0o600); err != nil {
		return nil, err
	}
	u.open[id] = created
	return &uploadOffset{ID: id}, nil
}

// makeRoom drops the uploads a device has not touched for the longest time. It returns false if
// all of them are in use.
func (u *uploads) makeRoom(d *device) bool {
	for {
		count := 0
		var oldest *upload
		for _, candidate := range u.open {
			if candidate.device.ID != d.ID {
				continue
			}
			count++
			if !candidate.busy() && (oldest == nil || candidate.usedAt.Before(oldest.usedAt)) {
				oldest = candidate
			}
		}
		if count < maxOpenPerDevice {
			return true
		}
		if oldest == nil {
			return false
		}
		u.remove(oldest)
	}
}

func (u *uploads) status(d *device, id string) (*uploadOffset, error) {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	found, err := u.get(d, id)
	if err != nil {
		return nil, err
	}
	return &uploadOffset{Offset: found.offset}, nil
}

func (u *uploads) appendChunk(d *device, id string, offset int64, body io.Reader) (*uploadOffset, error) {
	u.mutex.Lock()
	target, err := u.get(d, id)
	if err == nil && (target.busy() || target.result != nil || offset != target.offset) {
		err = wrongOffset(target.offset)
	}
	if err != nil {
		u.mutex.Unlock()
		return nil, err
	}
	target.receiving = true
	u.mutex.Unlock()

	room := min(u.chunkSize, target.size-offset)
	var written int64
	if err = u.reserve(room); err == nil {
		written, err = u.write(target.path, body, room)
		u.release(room)
	}

	u.mutex.Lock()
	defer u.mutex.Unlock()
	// Whatever arrived before a lost connection is kept, the client continues from there.
	target.offset += written
	target.receiving = false
	target.usedAt = time.Now()
	if err != nil {
		return nil, err
	}
	return &uploadOffset{Offset: target.offset}, nil
}

func (u *uploads) write(path string, body io.Reader, room int64) (int64, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return 0, err
	}
	written, err := io.Copy(file, io.LimitReader(body, room))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && written == room {
		if extra, _ := io.CopyN(io.Discard, body, 1); extra > 0 {
			err = fail(http.StatusRequestEntityTooLarge, "too_large")
		}
	}
	return written, err
}

// finish passes the file on to Immich. Repeated calls get the same result, even while it is still
// running, and it goes on if the client disconnects.
func (u *uploads) finish(d *device, id string) (*uploadResult, error) {
	u.mutex.Lock()
	target, err := u.get(d, id)
	if err != nil {
		u.mutex.Unlock()
		return nil, err
	}
	if target.result != nil {
		defer u.mutex.Unlock()
		return target.result, nil
	}
	if target.finishing == nil {
		if target.receiving || target.offset != target.size {
			defer u.mutex.Unlock()
			return nil, wrongOffset(target.offset)
		}
		target.finishing, target.err = make(chan struct{}), nil
		go u.sendToImmich(target)
	}
	done := target.finishing
	u.mutex.Unlock()

	<-done
	u.mutex.Lock()
	defer u.mutex.Unlock()
	if target.result == nil && target.err == nil {
		return nil, wrongOffset(target.offset) // another attempt is running already
	}
	return target.result, target.err
}

func (u *uploads) sendToImmich(target *upload) {
	result, err := func() (*uploadResult, error) {
		info, err := u.immich.getInfo()
		if err != nil {
			return nil, err
		}
		assetID, status, err := u.immich.addToAlbum(target.path, target.fileName, target.modifiedAt)
		if err != nil {
			return nil, err
		}
		if err := u.store.logUpload(target.device, target.fileName, assetID, status); err != nil {
			return nil, err
		}
		favorite, err := u.store.isFavorite(target.device.ID, assetID)
		if err != nil {
			return nil, err
		}
		return &uploadResult{Status: status, ID: assetID, Video: info.isVideo(target.fileName), Favorite: favorite}, nil
	}()

	u.mutex.Lock()
	defer u.mutex.Unlock()
	details := []any{"name", target.device.Name, "file", target.fileName, "bytes", target.size}
	if err != nil {
		err = logged(err, details...)
		slog.Error("Upload failed", append(details, "reason", err)...)
	} else {
		slog.Info("Uploaded", append(details, "result", result.Status, "asset", result.ID)...)
		if err := os.Remove(target.path); err != nil {
			slog.Error("Cannot delete an uploaded file", "error", err)
		}
	}
	target.result, target.err = result, err
	target.usedAt = time.Now()
	close(target.finishing)
	target.finishing = nil
}

func (u *uploads) cancel(d *device, id string) error {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	target, err := u.get(d, id)
	if err != nil {
		return err
	}
	if target.busy() {
		return fail(http.StatusConflict, "busy")
	}
	u.remove(target)
	return nil
}

func (u *uploads) remove(target *upload) {
	if err := os.Remove(target.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Error("Cannot delete an unfinished upload", "error", err)
	}
	delete(u.open, target.id)
}

// cleanUp removes abandoned uploads and those of devices that are no longer signed in.
func (u *uploads) cleanUp(signedIn map[string]bool, now time.Time) {
	u.mutex.Lock()
	defer u.mutex.Unlock()
	for _, candidate := range u.open {
		expired := now.Sub(candidate.usedAt) > uploadExpires
		// The device may have signed in after the list was made, so give it a moment.
		gone := !signedIn[candidate.device.ID] && now.Sub(candidate.usedAt) > time.Minute
		if (expired || gone) && !candidate.busy() {
			u.remove(candidate)
		}
	}
}

func wrongOffset(offset int64) error {
	return &apiError{status: http.StatusConflict, code: "wrong_offset", details: map[string]any{"offset": offset}}
}

func cleanFileName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || char == unicode.ReplacementChar {
			return -1
		}
		return char
	}, name))
	runes := []rune(name)
	if len(runes) <= 200 {
		return name
	}
	extension := []rune(path.Ext(name))
	extension = extension[:min(len(extension), 20)]
	return string(runes[:200-len(extension)]) + string(extension)
}
