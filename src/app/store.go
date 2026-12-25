package app

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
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
		public_key BLOB NOT NULL DEFAULT x'',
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
	CREATE INDEX IF NOT EXISTS uploads_by_device ON uploads (device_id, asset_id);
	-- Signed out by a new password. They get their uploads back when they sign in again.
	CREATE TABLE IF NOT EXISTS locked_devices (
		token_hash TEXT PRIMARY KEY,
		id TEXT NOT NULL,
		name TEXT NOT NULL,
		last_seen_at TEXT NOT NULL
	);
	-- A single row, to notice that the password has changed
	CREATE TABLE IF NOT EXISTS password (salt BLOB NOT NULL, hash BLOB NOT NULL);`

// store keeps the signed-in devices and the upload log. Of device tokens it only knows the hash.
type store struct {
	db *sql.DB
}

type device struct {
	ID, Name, CreatedAt, LastSeenAt string
	PublicKey                       []byte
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
		return nil, fmt.Errorf("DATA_DIR cannot be created: %w", err)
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
		return nil, fmt.Errorf("The database in DATA_DIR (%s) cannot be used. Is the folder writable for this user? %w", dataDir, err)
	}
	if err := addPublicKeys(db); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db}, nil
}

// addPublicKeys updates databases from before devices had a key. These devices sign in once more.
func addPublicKeys(db *sql.DB) error {
	var exists bool
	err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('devices') WHERE name = 'public_key')").Scan(&exists)
	if err == nil && !exists {
		_, err = db.Exec("ALTER TABLE devices ADD COLUMN public_key BLOB NOT NULL DEFAULT x''")
	}
	return err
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

// createDevice signs in a device. With the cookie of an earlier sign-in, it replaces that one. If the
// name is the same as well, it is the same person and keeps the uploads.
func (s *store) createDevice(name string, publicKey []byte, oldToken string) (token string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	token = base64.RawURLEncoding.EncodeToString(randomBytes(32))
	id, now := hex.EncodeToString(randomBytes(8)), timestamp()
	if _, err := tx.Exec(`INSERT INTO devices (id, name, token_hash, public_key, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)`, id, name, hashToken(token), publicKey, now, now); err != nil {
		return "", err
	}
	for _, table := range []string{"devices", "locked_devices"} {
		var oldID, oldName string
		err := tx.QueryRow("DELETE FROM "+table+" WHERE token_hash = ? RETURNING id, name", hashToken(oldToken)).Scan(&oldID, &oldName)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err == nil && oldName == name {
			_, err = tx.Exec("UPDATE uploads SET device_id = ? WHERE device_id = ?", id, oldID)
		}
		if err != nil {
			return "", err
		}
	}
	return token, tx.Commit()
}

// usePassword signs out all devices if the password is not the one from the last start. The result
// is their number.
func (s *store) usePassword(password string) (signedOut int64, err error) {
	var salt, known []byte
	err = s.db.QueryRow("SELECT salt, hash FROM password").Scan(&salt, &known)
	first := errors.Is(err, sql.ErrNoRows)
	if err != nil && !first {
		return 0, err
	}
	if !first {
		hash, err := slowHash(password, salt)
		if err != nil || subtle.ConstantTimeCompare(hash, known) == 1 {
			return 0, err
		}
	}
	salt = randomBytes(16)
	hash, err := slowHash(password, salt)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if !first {
		if _, err := tx.Exec(`INSERT INTO locked_devices (token_hash, id, name, last_seen_at)
			SELECT token_hash, id, name, last_seen_at FROM devices`); err != nil {
			return 0, err
		}
		if signedOut, err = affected(tx.Exec("DELETE FROM devices")); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec("DELETE FROM password"); err != nil {
		return 0, err
	}
	if _, err := tx.Exec("INSERT INTO password (salt, hash) VALUES (?, ?)", salt, hash); err != nil {
		return 0, err
	}
	return signedOut, tx.Commit()
}

const hashRounds = 600_000

// slowHash makes guessing the password expensive for someone who got hold of the database.
func slowHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, hashRounds, sha256.Size)
}

// lockedName returns the name of a device that a new password signed out, or "" for any other.
func (s *store) lockedName(token string) (name string, err error) {
	err = s.db.QueryRow("SELECT name FROM locked_devices WHERE token_hash = ?", hashToken(token)).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// findDevice returns nil if the token is not valid (any more).
func (s *store) findDevice(token string) (*device, error) {
	return s.device("token_hash", hashToken(token))
}

func (s *store) deviceByID(id string) (*device, error) { return s.device("id", id) }

func (s *store) device(column, value string) (*device, error) {
	var d device
	err := s.db.QueryRow("SELECT id, name, public_key FROM devices WHERE "+column+" = ?", value).Scan(&d.ID, &d.Name, &d.PublicKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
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
	if _, err := s.db.Exec("DELETE FROM locked_devices"); err != nil {
		return 0, err
	}
	return affected(s.db.Exec("DELETE FROM devices"))
}

// removeUnused signs out devices that have not been here since a point in time.
func (s *store) removeUnused(since time.Time) error {
	limit := since.UTC().Format(timeFormat)
	if _, err := s.db.Exec("DELETE FROM locked_devices WHERE last_seen_at < ?", limit); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM devices WHERE last_seen_at < ?", limit)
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
