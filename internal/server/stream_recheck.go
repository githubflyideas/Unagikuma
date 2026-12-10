package server

import "strings"

// authChanging reports whether a request can end somebody's right to stream:
// accounts, the session (sign-out, password) and API tokens.
func authChanging(path string) bool {
	for _, p := range []string{"/api/v1/users", "/api/v1/session", "/api/v1/tokens"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
