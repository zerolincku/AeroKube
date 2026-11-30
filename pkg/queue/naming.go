package queue

import (
	"fmt"
	"strings"
	"unicode"
)

func topicSubscriberQueueName(topic string, subscriber string) string {
	return fmt.Sprintf("topic_%s__%s", normalizeName(topic), normalizeName(subscriber))
}

func normalizeName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "default"
	}
	var b strings.Builder
	lastUnderscore := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "default"
	}
	return out
}
