package server

import (
	"net/http"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/notify"
)

// readOnly reports a caller who cannot change the configuration (a viewer or
// a token without write scope): what it reads has passwords and tokens hidden.
func readOnly(r *http.Request) bool {
	ai := authOf(r)
	return ai != nil && !ai.scopes["write"] && !ai.scopes["admin"]
}

// redactConfig hides the passwords and tokens written in a configuration text.
func redactConfig(text string) string {
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		f := strings.Fields(ln)
		for _, w := range f {
			if k, v, ok := strings.Cut(w, "="); ok && v != "" && secretOpt(k) && !strings.Contains(v, "${") {
				ln = strings.Replace(ln, w, k+"=***", 1)
			}
		}
		lines[i] = notify.ScrubText(ln)
	}
	return strings.Join(lines, "\n")
}

func redactOpts(opts map[string]string) map[string]string {
	for k, v := range opts {
		if secretOpt(k) && !strings.Contains(v, "${") {
			opts[k] = "***"
		} else {
			opts[k] = notify.ScrubText(v)
		}
	}
	return opts
}

func secretOpt(k string) bool {
	k = strings.ToLower(k)
	return isSecretKey(k) || k == "bearer" || k == "basic"
}
