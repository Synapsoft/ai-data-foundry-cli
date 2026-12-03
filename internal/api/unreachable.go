package api

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// CodeServerUnreachable is the machine code for connection failures. Used in the CLI error.code and as the prefix of MCP tool error messages.
const CodeServerUnreachable = "server_unreachable"

// UnreachableError is a failure to connect to the AIDF server at all (connection refused, DNS failure, connect timeout).
// Unlike failures after a response (APIError), the request never reached the server, so write requests were not applied either.
type UnreachableError struct {
	BaseURL string
	Source  string // where the address came from: "flag", "env", "file", "default" (config.Config.BaseURLSource). Empty means no source is shown
	Err     error  // the original network error. Not put in the user message, only in details
}

var sourceLabels = map[string]string{
	"flag":    "--base-url flag",
	"env":     "environment variable AIDF_BASE_URL",
	"file":    "config file base_url",
	"default": "default",
}

// Message is the human-readable hint. It contains only the address, its source and what to check, never internal error text.
func (e *UnreachableError) Message() string {
	where := e.BaseURL
	if label, ok := sourceLabels[e.Source]; ok {
		where += ", " + label
	}
	return fmt.Sprintf("Cannot connect to the AIDF server (%s). Check that the server is running and the address is correct. "+
		"The address is chosen in the order --base-url > AIDF_BASE_URL > aidf config set base_url", where)
}

// Error prefixes the code. MCP tool errors carry only this text, so the code lets callers tell connection failures apart.
func (e *UnreachableError) Error() string { return CodeServerUnreachable + ": " + e.Message() }

// Unwrap exposes the original error so callers' checks such as context.DeadlineExceeded keep working.
func (e *UnreachableError) Unwrap() error { return e.Err }

// unreachable reports whether the request failed before reaching the server. connected reports whether a TCP connection was made.
// If the request deadline expires while connecting, Transport returns a context error instead of a dial error, so connected decides.
// Requests canceled by the user are not connection failures.
func unreachable(err error, connected bool) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var dns *net.DNSError
	var op *net.OpError
	if errors.As(err, &dns) || (errors.As(err, &op) && op.Op == "dial") {
		return true
	}
	return !connected && errors.Is(err, context.DeadlineExceeded)
}
