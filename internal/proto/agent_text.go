package proto

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

func ValidateAgentText(text string) error {
	if strings.TrimSpace(text) == "" || len(text) > 16*1024 || !utf8.ValidString(text) {
		return errors.New("message must contain 1–16384 bytes of UTF-8 text")
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return errors.New("terminal control characters are not allowed")
		}
	}
	return nil
}
