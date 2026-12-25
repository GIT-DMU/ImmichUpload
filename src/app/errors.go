package app

import (
	"crypto/rand"
	"fmt"
)

// apiError is an error the browser gets to see. The code selects the text shown there.
type apiError struct {
	status  int
	code    string
	details map[string]any
}

func (e *apiError) Error() string { return e.code }

func fail(status int, code string) error { return &apiError{status: status, code: code} }

func newUUID() string {
	var data [16]byte
	rand.Read(data[:])
	data[6] = data[6]&0x0f | 0x40
	data[8] = data[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[:4], data[4:6], data[6:8], data[8:10], data[10:])
}
