package plugin

import (
	"context"
	"net"
	"strings"

	"metasucherengine/internal/models"
)

// selfInfo answers questions about the visitor's own connection: the address
// the instance sees and the browser identity it received.
//
// The address comes from the limiter's resolver, which only trusts
// X-Forwarded-For behind a configured proxy — so this cannot be used to reflect
// an attacker-controlled string back into the page.
type selfInfo struct{}

func (s *selfInfo) Name() string { return "self_info" }

// ipPhrases are matched exactly after normalisation. "ip" alone is
// deliberately absent: it is also a common search term.
var ipPhrases = map[string]bool{
	"my ip": true, "my ip address": true, "my public ip": true,
	"what is my ip": true, "what's my ip": true, "whats my ip": true,
	"what is my ip address": true, "what's my ip address": true,
	"whats my ip address": true, "what is my public ip": true,
	"tell me my ip": true, "show my ip": true,
}

// uaPhrases ask for the browser identity.
var uaPhrases = map[string]bool{
	"my user agent": true, "my useragent": true, "my user-agent": true,
	"what is my user agent": true, "what's my user agent": true,
	"whats my user agent": true, "what is my user-agent": true,
	"my browser": true, "what is my browser": true,
	"what browser am i using": true, "which browser am i using": true,
}

// normalizePhrase lowercases, collapses whitespace and drops a trailing
// question mark.
func normalizePhrase(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimSuffix(text, "?")
	return strings.Join(strings.Fields(text), " ")
}

func (s *selfInfo) Answer(ctx context.Context, q Query) (*Answer, error) {
	phrase := normalizePhrase(q.Text)
	if phrase == "" {
		return nil, nil
	}

	if ipPhrases[phrase] {
		answer := "This instance cannot see your IP address."
		if ip := strings.TrimSpace(q.ClientIP); net.ParseIP(ip) != nil {
			answer = "Your IP address is " + ip + " as seen by this instance."
		}
		return &Answer{Answers: []models.Answer{{
			Answer: answer,
			Engine: s.Name(),
		}}}, nil
	}

	if uaPhrases[phrase] {
		agent := strings.TrimSpace(q.UserAgent)
		if agent == "" {
			return &Answer{Answers: []models.Answer{{
				Answer: "No User-Agent header was sent.",
				Engine: s.Name(),
			}}}, nil
		}
		return &Answer{Answers: []models.Answer{{
			Answer: "Your browser identifies itself as: " + previewText(agent, 200),
			Engine: s.Name(),
		}}}, nil
	}

	return nil, nil
}
