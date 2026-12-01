package events

import (
	"encoding/json"
	"slices"

	"mobius/internal/redact"
)

// Redacted returns a copy suitable for persistence.
func Redacted(event Event) Event {
	event.Content = redact.Redact(event.Content)
	event.ToolArgs = redact.Redact(event.ToolArgs)
	event.ToolOutput = redact.Redact(event.ToolOutput)
	event.ToolError = redact.Redact(event.ToolError)
	event.ContentRef = redact.Redact(event.ContentRef)
	event.Preview = redact.Redact(event.Preview)
	event.ToolCalls = slices.Clone(event.ToolCalls)
	for i := range event.ToolCalls {
		call := &event.ToolCalls[i]
		args := redact.Redact(call.Function.Arguments)
		if !json.Valid([]byte(args)) {
			args = "{}"
		}
		call.Function.Arguments = args
	}
	return event
}
