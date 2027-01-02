// Package api — RFC 9457 Problem Details and RFC 6585 rate-limit response helpers.
package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// ProblemDetails represents an RFC 9457 Problem Details HTTP error payload.
type ProblemDetails struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail"`
	Instance string `json:"instance,omitempty"`
	Code     string `json:"code,omitempty"`
}

func problemTypeURI(code string) string {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return "about:blank"
	}
	slug := strings.ToLower(strings.ReplaceAll(trimmed, "_", "-"))
	return "urn:sparkve:problem:" + slug
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	title := http.StatusText(status)
	if title == "" {
		title = "Error"
	}
	instance := ""
	if r != nil && r.URL != nil {
		instance = r.URL.Path
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ProblemDetails{
		Type:     problemTypeURI(code),
		Title:    title,
		Status:   status,
		Detail:   detail,
		Instance: instance,
		Code:     code,
	})
}

func writeTooManyRequests(w http.ResponseWriter, r *http.Request, retrySec int, msg string) {
	if retrySec < 1 {
		retrySec = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retrySec))
	writeProblem(w, r, http.StatusTooManyRequests, "RATE_LIMITED", msg)
}
