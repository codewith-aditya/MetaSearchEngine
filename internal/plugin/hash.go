package plugin

import (
	"context"
	"crypto/md5"  //nolint:gosec // a hash lookup tool, not a security primitive
	"crypto/sha1" //nolint:gosec // ditto
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"net/url"
	"strings"

	"metasucherengine/internal/models"
)

// hash answers "sha256 of foo" style queries: local digests and encodings.
type hash struct{}

func (h *hash) Name() string { return "hash" }

// maxHashPayload bounds the input, so a long query cannot be used to burn CPU
// on a digest.
const maxHashPayload = 1000

// digestCommands maps the command word to a digest function.
var digestCommands = map[string]func(string) string{
	"md5": func(s string) string {
		sum := md5.Sum([]byte(s)) //nolint:gosec // see the package comment
		return hex.EncodeToString(sum[:])
	},
	"sha1": func(s string) string {
		sum := sha1.Sum([]byte(s)) //nolint:gosec // see the package comment
		return hex.EncodeToString(sum[:])
	},
	"sha256": func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	},
	"sha512": func(s string) string {
		sum := sha512.Sum512([]byte(s))
		return hex.EncodeToString(sum[:])
	},
	"crc32": func(s string) string {
		return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(s)))
	},
}

// splitFirstWord splits "sha256 of hello" into ("sha256", "of hello").
func splitFirstWord(text string) (string, string) {
	text = strings.TrimSpace(text)
	for i, r := range text {
		if r == ' ' || r == '\t' || r == ':' || r == '(' {
			return text[:i], text[i:]
		}
	}
	return text, ""
}

// trimPayload strips the connectors people write before the payload.
func trimPayload(rest string) string {
	rest = strings.TrimSpace(rest)
	rest = strings.TrimPrefix(rest, "(")
	rest = strings.TrimSuffix(rest, ")")
	rest = strings.TrimSpace(rest)

	// A bare connector ("sha256 of") is not a payload.
	switch strings.ToLower(rest) {
	case "of", "for", "=", ":", "-", "->", "":
		return ""
	}

	lower := strings.ToLower(rest)
	for _, prefix := range []string{"of ", "for ", "=", ":", "-", "->"} {
		if strings.HasPrefix(lower, prefix) {
			rest = strings.TrimSpace(rest[len(prefix):])
			break
		}
	}
	return rest
}

func (h *hash) Answer(ctx context.Context, q Query) (*Answer, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return nil, nil
	}

	command, rest := splitFirstWord(text)
	command = strings.ToLower(strings.TrimSuffix(command, ":"))
	payload := trimPayload(rest)

	switch command {
	case "base64", "base64encode", "base64decode":
		return h.base64(command, payload)
	case "urlencode", "urldecode", "url":
		return h.urlEncoding(command, payload)
	}

	digest, ok := digestCommands[command]
	if !ok {
		return nil, nil
	}
	if payload == "" || len(payload) > maxHashPayload {
		return nil, nil
	}

	return &Answer{
		Answers: []models.Answer{{
			Answer: fmt.Sprintf("%s(%q) = %s", strings.ToUpper(command), previewText(payload, 40), digest(payload)),
			Engine: h.Name(),
		}},
	}, nil
}

// base64 handles "base64 encode x" and "base64 decode y".
func (h *hash) base64(command, payload string) (*Answer, error) {
	mode := "encode"
	if strings.HasPrefix(command, "base64decode") {
		mode = "decode"
	} else if lower := strings.ToLower(payload); strings.HasPrefix(lower, "encode ") || strings.HasPrefix(lower, "decode ") {
		if strings.HasPrefix(lower, "decode ") {
			mode = "decode"
		}
		payload = strings.TrimSpace(payload[len("encode "):])
	}

	if payload == "" || len(payload) > maxHashPayload {
		return nil, nil
	}

	if mode == "decode" {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
		if err != nil {
			if raw, rawErr := base64.RawStdEncoding.DecodeString(strings.TrimSpace(payload)); rawErr == nil {
				decoded = raw
			} else {
				// Not valid base64: decline rather than show an error page.
				return nil, nil
			}
		}
		return &Answer{Answers: []models.Answer{{
			Answer: fmt.Sprintf("base64 decode(%q) = %s", previewText(payload, 40), printable(decoded)),
			Engine: h.Name(),
		}}}, nil
	}

	encoded := base64.StdEncoding.EncodeToString([]byte(payload))
	return &Answer{Answers: []models.Answer{{
		Answer: fmt.Sprintf("base64 encode(%q) = %s", previewText(payload, 40), encoded),
		Engine: h.Name(),
	}}}, nil
}

// urlEncoding handles "url encode x" / "url decode y".
func (h *hash) urlEncoding(command, payload string) (*Answer, error) {
	mode := "encode"
	lower := strings.ToLower(payload)
	switch {
	case strings.HasPrefix(lower, "encode "):
		payload = strings.TrimSpace(payload[len("encode "):])
	case strings.HasPrefix(lower, "decode "):
		mode = "decode"
		payload = strings.TrimSpace(payload[len("decode "):])
	case strings.HasPrefix(command, "urldecode"):
		mode = "decode"
	}
	if payload == "" || len(payload) > maxHashPayload {
		return nil, nil
	}

	if mode == "decode" {
		decoded, err := url.QueryUnescape(payload)
		if err != nil {
			return nil, nil
		}
		return &Answer{Answers: []models.Answer{{
			Answer: fmt.Sprintf("url decode(%q) = %s", previewText(payload, 40), decoded),
			Engine: h.Name(),
		}}}, nil
	}

	return &Answer{Answers: []models.Answer{{
		Answer: fmt.Sprintf("url encode(%q) = %s", previewText(payload, 40), url.QueryEscape(payload)),
		Engine: h.Name(),
	}}}, nil
}

// previewText shortens the input shown back to the user.
func previewText(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

// printable keeps a decoded payload from injecting control characters into the
// answer. Only tab and newline survive, everything else non-printable is
// replaced.
func printable(data []byte) string {
	var b strings.Builder
	b.Grow(len(data))
	for _, r := range string(data) {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			b.WriteRune('·')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
