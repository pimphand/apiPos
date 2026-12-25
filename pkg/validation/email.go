package validation

import (
	"net/mail"
	"strings"
)

func Email(value string) bool {
	value = strings.TrimSpace(value)
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}
