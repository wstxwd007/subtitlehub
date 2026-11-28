package providers

import "mime"

func parseMIME(value string) (string, map[string]string, error) {
	return mime.ParseMediaType(value)
}
