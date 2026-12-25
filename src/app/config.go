package app

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Version is the release this is based on. It is set when an image is built.
var Version = "dev"

const megabyte = 1 << 20

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Config struct {
	ImmichURL    string
	ImmichAPIKey string
	AlbumID      string
	Password     string
	Title        string
	Language     string
	TrustProxy   bool
	ShowVersion  bool
	MaxFileSize  int64
	ChunkSize    int64
	Port         int
	DataDir      string
}

// LoadConfig reads the environment variables. The error lists every problem at once.
// languages are those the interface is available in.
func LoadConfig(getenv func(string) string, languages []string) (Config, error) {
	var problems []string

	// Every setting can also be read from a file (Docker secrets): NAME_FILE=/run/secrets/name
	read := func(name string) string {
		file := getenv(name + "_FILE")
		if file == "" {
			return strings.TrimSpace(getenv(name))
		}
		content, err := os.ReadFile(file)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s_FILE cannot be read: %v", name, err))
		}
		return strings.TrimSpace(string(content))
	}
	number := func(name string, fallback, min, max int) int {
		raw := read(name)
		if raw == "" {
			return fallback
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < min || value > max {
			problems = append(problems, fmt.Sprintf("%s must be a whole number from %d to %d", name, min, max))
		}
		return value
	}

	config := Config{
		ImmichURL:    strings.TrimSuffix(strings.TrimRight(read("IMMICH_URL"), "/"), "/api"),
		ImmichAPIKey: read("IMMICH_API_KEY"),
		AlbumID:      read("IMMICH_ALBUM_ID"),
		Password:     read("UPLOAD_PASSWORD"),
		Title:        read("APP_TITLE"),
		Language:     strings.ToLower(read("APP_LANGUAGE")),
		TrustProxy:   read("TRUST_PROXY") == "true",
		ShowVersion:  read("SHOW_VERSION") != "false",
		MaxFileSize:  int64(number("MAX_FILE_SIZE_MB", 4096, 1, 1<<20)) * megabyte,
		ChunkSize:    int64(number("CHUNK_SIZE_MB", 16, 1, 1024)) * megabyte,
		Port:         number("PORT", 8080, 1, 65535),
		DataDir:      dataDir(getenv),
	}
	if config.Title == "" {
		config.Title = "ImmichUpload"
	}
	if config.Language == "" {
		config.Language = "en"
	}
	if !slices.Contains(languages, config.Language) {
		problems = append(problems, fmt.Sprintf("APP_LANGUAGE %q is not supported, available: %s",
			config.Language, strings.Join(languages, ", ")))
	}
	if !strings.HasPrefix(config.ImmichURL, "http://") && !strings.HasPrefix(config.ImmichURL, "https://") {
		problems = append(problems, "IMMICH_URL must start with http:// or https://")
	}
	if config.ImmichAPIKey == "" {
		problems = append(problems, "IMMICH_API_KEY is missing")
	} else if strings.ContainsFunc(config.ImmichAPIKey, func(char rune) bool { return char <= ' ' || char > '~' }) {
		problems = append(problems, "IMMICH_API_KEY contains characters that do not belong there")
	}
	if !uuidPattern.MatchString(config.AlbumID) {
		problems = append(problems, "IMMICH_ALBUM_ID must be the UUID from the album URL")
	}
	if len([]rune(config.Password)) < 8 {
		problems = append(problems, "UPLOAD_PASSWORD must have at least 8 characters")
	}
	if len(problems) > 0 {
		return Config{}, errors.New("Invalid configuration:\n- " + strings.Join(problems, "\n- "))
	}
	return config, nil
}

func dataDir(getenv func(string) string) string {
	if dir := getenv("DATA_DIR"); dir != "" {
		return dir
	}
	return "./data"
}
