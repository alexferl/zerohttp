package sse

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// formatEvent renders an event in the SSE wire format. defaultRetry is used
// when the event does not set Retry.
func formatEvent(event Event, defaultRetry time.Duration) (string, error) {
	// Validate ID and Name per SSE spec: must not contain CR, LF, or NULL.
	if strings.ContainsAny(event.ID, "\r\n\x00") {
		return "", fmt.Errorf("sse: event ID must not contain CR, LF, or NULL")
	}
	if strings.ContainsAny(event.Name, "\r\n") {
		return "", fmt.Errorf("sse: event name must not contain CR or LF")
	}

	var buf strings.Builder

	if event.ID != "" {
		buf.WriteString("id: ")
		buf.WriteString(event.ID)
		buf.WriteByte('\n')
	}

	if event.Name != "" {
		buf.WriteString("event: ")
		buf.WriteString(event.Name)
		buf.WriteByte('\n')
	}

	retry := event.Retry
	if retry == 0 {
		retry = defaultRetry
	}
	if retry > 0 {
		buf.WriteString("retry: ")
		buf.WriteString(strconv.FormatInt(retry.Milliseconds(), 10))
		buf.WriteByte('\n')
	}

	if len(event.Data) > 0 {
		for line := range strings.SplitSeq(normalizeLineEndings(string(event.Data)), "\n") {
			buf.WriteString("data: ")
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	} else {
		buf.WriteString("data: \n")
	}

	// Empty line terminates the event.
	buf.WriteByte('\n')

	return buf.String(), nil
}

// formatComment renders an SSE comment.
func formatComment(comment string) string {
	var buf strings.Builder
	for line := range strings.SplitSeq(normalizeLineEndings(comment), "\n") {
		buf.WriteString(": ")
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	return buf.String()
}

// cloneEvent returns event with an independent copy of Data, so callers and
// consumers cannot mutate shared event payloads.
func cloneEvent(event Event) Event {
	event.Data = slices.Clone(event.Data)
	return event
}
