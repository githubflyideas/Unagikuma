package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/notify"
)

// readOnly reports a caller who is not an administrator (a viewer, an
// operator, a token without admin scope): what it reads has passwords and
// tokens hidden. Saving a record keeps the stored value where it sends ***.
func readOnly(r *http.Request) bool {
	ai := authOf(r)
	return ai != nil && !ai.scopes["admin"]
}

// keepHidden puts back the stored passwords and tokens of a record the caller
// saved with the hidden ones (***) still in it, reporting whether any stored
// secret was restored.
func keepHidden(spec *config.RecordSpec, cur map[string]string, curTarget string) (restored bool) {
	var opts []config.Opt
	for _, o := range spec.Opts {
		if o.Value == "***" && hiddenOpt(o.Key) {
			if v := cur[o.Key]; v != "" {
				o.Value = v
				restored = true
			} else {
				continue
			}
		}
		opts = append(opts, o)
	}
	spec.Opts = opts
	if curTarget != "" {
		if spec.Target != curTarget && spec.Target == notify.ScrubText(curTarget) {
			spec.Target = curTarget
			restored = true
		} else if strings.Contains(spec.Target, "://***@") {
			nu, err1 := url.Parse(spec.Target)
			ou, err2 := url.Parse(curTarget)
			if err1 == nil && err2 == nil && ou.User != nil && strings.EqualFold(nu.Scheme, ou.Scheme) && strings.EqualFold(nu.Host, ou.Host) {
				nu.User = ou.User
				spec.Target = nu.String()
				restored = true
			}
		}
	}
	return restored
}

func sameTargetEndpoint(a, b string) bool {
	if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) {
		return true
	}
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 == nil && err2 == nil && ua.Host != "" && ub.Host != "" {
		return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
	}
	return false
}

func specOpt(spec config.RecordSpec, key string) string {
	for _, o := range spec.Opts {
		if strings.EqualFold(o.Key, key) {
			return o.Value
		}
	}
	return ""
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
		if hiddenOpt(k) && !strings.Contains(v, "${") {
			opts[k] = "***"
		} else {
			opts[k] = notify.ScrubText(v)
		}
	}
	return opts
}

// hiddenOpt are the options a non-administrator reads as ***: passwords and
// tokens, and what a check sends (a request body, headers, bytes), which
// can carry them in any form.
func hiddenOpt(k string) bool {
	k = strings.ToLower(k)
	return secretOpt(k) || k == "body" || k == "send" || k == "send-hex" || strings.HasPrefix(k, "header.")
}

func secretOpt(k string) bool {
	return isSecretKey(k)
}
