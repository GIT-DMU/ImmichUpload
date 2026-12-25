package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/GIT-DMU/ImmichUpload/src/web"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

// TestTranslationsAreComplete compares every language with English: same keys, same placeholders.
func TestTranslationsAreComplete(t *testing.T) {
	english := load(t, "en")
	for _, language := range web.Languages() {
		translation := load(t, language)
		for key, text := range english {
			if translation[key] == "" {
				t.Errorf("%s: %s is missing", language, key)
			} else if !slices.Equal(placeholders(text), placeholders(translation[key])) {
				t.Errorf("%s: %s needs the placeholders %v", language, key, placeholders(text))
			}
		}
		for key := range translation {
			if _, known := english[key]; !known && !pluralForm.MatchString(key) {
				t.Errorf("%s: %s does not exist in English", language, key)
			}
		}
	}
}

// TestServerErrorsHaveAText makes sure that nobody only reads "Something went wrong" for no reason.
func TestServerErrorsHaveAText(t *testing.T) {
	english := load(t, "en")
	// Handled by the page itself, or only possible with hand-made requests
	internal := []string{"signed_out", "wrong_offset", "upload_unknown", "invalid_request", "not_found", "not_allowed", "foreign_site"}
	files, _ := filepath.Glob("../src/app/*.go")
	codes := 0
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range errorCode.FindAllStringSubmatch(string(content), -1) {
			codes++
			if english["errors."+match[1]] == "" && !slices.Contains(internal, match[1]) {
				t.Errorf("%s: %s has no text", file, match[1])
			}
		}
	}
	if codes < 20 {
		t.Fatal("only", codes, "errors found")
	}
}

var errorCode = regexp.MustCompile(`(?:fail\([^"\n]+, |code: )"(\w+)"`)

// Some languages have more plural forms than English.
var pluralForm = regexp.MustCompile(`\.(zero|two|few|many)$`)

func placeholders(text string) []string {
	found := placeholder.FindAllString(text, -1)
	slices.Sort(found)
	return found
}

// load returns the texts of a language with keys like "errors.network".
func load(t *testing.T, language string) map[string]string {
	content, err := os.ReadFile("../src/web/locales/" + language + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := json.Unmarshal(content, &tree); err != nil {
		t.Fatalf("%s: %v", language, err)
	}
	texts := map[string]string{}
	var flatten func(prefix string, node map[string]any)
	flatten = func(prefix string, node map[string]any) {
		for key, value := range node {
			switch value := value.(type) {
			case string:
				texts[prefix+key] = value
			case map[string]any:
				flatten(prefix+key+".", value)
			default:
				t.Errorf("%s: %s%s must be a text", language, prefix, key)
			}
		}
	}
	flatten("", tree)
	return texts
}
