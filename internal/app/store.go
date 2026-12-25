package app

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const timeFormat = "2006-01-02T15:04:05.000Z"

const schema = `
	CREATE TABLE IF NOT EXISTS devices (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		created_at TEXT NOT NULL,
		last_seen_at TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS uploads (
		asset_id TEXT NOT NULL,
		device_id TEXT NOT NULL,
		device_name TEXT NOT NULL,
		file_name TEXT NOT NULL,
		status TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS uploads_by_device ON uploads (device_id, asset_id);`

// store keeps the signed-in devices and the upload log. Of device tokens it only knows the hash.
type store struct {
	db *sql.DB
}

type device struct {
	ID, Name, CreatedAt, LastSeenAt string
	Uploads                         int
}

type loggedUpload struct {
	CreatedAt, DeviceName, FileName, Status, AssetID string
}

type photo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	UploadedAt string `json:"uploadedAt"`
	Video      bool   `json:"video"`
	cursor     int64
}

func openStore(dataDir string) (*store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := url.URL{Path: filepath.ToSlash(filepath.Join(dataDir, "immichupload.db"))}
	options := "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=temp_store(MEMORY)"
	db, err := sql.Open("sqlite", "file:"+path.EscapedPath()+options)
	if err != nil {
		return nil, err
	}
	// One connection avoids lock conflicts within this process. Every query is tiny.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db}, nil
}

func (s *store) close() error { return s.db.Close() }

func timestamp() string { return time.Now().UTC().Format(timeFormat) }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomBytes(count int) []byte {
	data := make([]byte, count)
	rand.Read(data) // never fails, see crypto/rand
	return data
}

func (s *store) createDevice(name string) (token string, err error) {
	token = base64.RawURLEncoding.EncodeToString(randomBytes(32))
	now := timestamp()
	_, err = s.db.Exec("INSERT INTO devices (id, name, token_hash, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?)",
		hex.EncodeToString(randomBytes(8)), name, hashToken(token), now, now)
	return token, err
}

// findDevice returns nil if the token is not valid (any more).
func (s *store) findDevice(token string) (*device, error) {
	var d device
	err := s.db.QueryRow("SELECT id, name FROM devices WHERE token_hash = ?", hashToken(token)).Scan(&d.ID, &d.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

func (s *store) touchDevice(id string) error {
	_, err := s.db.Exec("UPDATE devices SET last_seen_at = ? WHERE id = ?", timestamp(), id)
	return err
}

func (s *store) listDevices() ([]device, error) {
	return query(s.db, func(rows *sql.Rows, d *device) error {
		return rows.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.LastSeenAt, &d.Uploads)
	}, `SELECT id, name, created_at, last_seen_at, (SELECT COUNT(*) FROM uploads WHERE device_id = devices.id)
		FROM devices ORDER BY last_seen_at DESC`)
}

func (s *store) revoke(id string) (int64, error) {
	return affected(s.db.Exec("DELETE FROM devices WHERE id = ?", id))
}

func (s *store) revokeAll() (int64, error) {
	return affected(s.db.Exec("DELETE FROM devices"))
}

// removeUnused signs out devices that have not been here since a point in time.
func (s *store) removeUnused(since time.Time) error {
	_, err := s.db.Exec("DELETE FROM devices WHERE last_seen_at < ?", since.UTC().Format(timeFormat))
	return err
}

func (s *store) logUpload(d *device, fileName, assetID, status string) error {
	_, err := s.db.Exec(
		"INSERT INTO uploads (asset_id, device_id, device_name, file_name, status, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		assetID, d.ID, d.Name, fileName, status, timestamp())
	return err
}

func (s *store) listUploads(limit int) ([]loggedUpload, error) {
	return query(s.db, func(rows *sql.Rows, u *loggedUpload) error {
		return rows.Scan(&u.CreatedAt, &u.DeviceName, &u.FileName, &u.Status, &u.AssetID)
	}, "SELECT created_at, device_name, file_name, status, asset_id FROM uploads ORDER BY created_at DESC LIMIT ?", limit)
}

// listPhotos returns what a device uploaded, newest first and without repetitions.
// The cursor of the last photo leads to the next page.
func (s *store) listPhotos(deviceID string, before int64, limit int) ([]photo, error) {
	return query(s.db, func(rows *sql.Rows, p *photo) error {
		return rows.Scan(&p.ID, &p.Name, &p.UploadedAt, &p.cursor)
	}, `SELECT asset_id, file_name, created_at, MAX(rowid) AS cursor
		FROM uploads WHERE device_id = ? GROUP BY asset_id HAVING cursor < ? ORDER BY cursor DESC LIMIT ?`,
		deviceID, before, limit)
}

func (s *store) countPhotos(deviceID string) (count int, err error) {
	err = s.db.QueryRow("SELECT COUNT(DISTINCT asset_id) FROM uploads WHERE device_id = ?", deviceID).Scan(&count)
	return count, err
}

func (s *store) hasUploaded(deviceID, assetID string) (found bool, err error) {
	err = s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM uploads WHERE device_id = ? AND asset_id = ?)", deviceID, assetID).
		Scan(&found)
	return found, err
}

func affected(result sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func query[T any](db *sql.DB, scan func(*sql.Rows, *T) error, statement string, args ...any) ([]T, error) {
	rows, err := db.Query(statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}
