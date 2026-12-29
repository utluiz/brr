package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The development server answers under the local names of this machine
// and its own port, and under no other name: a web site that points a
// name of its own at this machine gets nothing.
func TestTheDevelopmentServerAnswersOnlyToLocalNames(t *testing.T) {
	served := 0
	handler := localOnly("127.0.0.1:5175", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ }))
	for host, want := range map[string]int{
		"127.0.0.1:5175":              http.StatusOK,
		"localhost:5175":              http.StatusOK,
		"[::1]:5175":                  http.StatusOK,
		"localhost:5176":              http.StatusForbidden, // another port
		"localhost":                   http.StatusForbidden,
		"evil.example:5175":           http.StatusForbidden,
		"127.0.0.1.evil.example:5175": http.StatusForbidden,
		"":                            http.StatusForbidden,
	} {
		request := httptest.NewRequest("GET", "/api/state", nil)
		request.Host = host
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Errorf("addressed as %q: status %d, want %d", host, response.Code, want)
		}
	}
	if served != 3 {
		t.Errorf("%d requests reached the pages, want 3", served)
	}
}
