package notify

import (
	"context"
	"fmt"
	"maps"
	"strings"
)

// sendEach sends one request per recipient to a service that takes one at a
// time. The message is delivered when one of them got it, as with the SMS
// providers; who did not is named in the kept answer. A refused key stops
// it: the next request would be refused as well.
func (s *Sender) sendEach(ctx context.Context, ch Channel, m *Message, field string, to []string, a Attempt) Attempt {
	var failed []string
	agg := failure{permanent: true}
	sent, last := 0, a
	for _, r := range to {
		one := ch
		one.Opts = maps.Clone(ch.Opts)
		one.Opts[field] = r
		req, check, err := s.build(ctx, one, m)
		x := Attempt{}
		if err != nil {
			classify(&x, err)
		} else {
			x = s.do(req, check, x)
		}
		last = x
		if x.OK {
			sent++
			continue
		}
		failed = append(failed, r+": "+x.Error)
		agg.permanent = agg.permanent && x.Permanent
		agg.retryAfter = max(agg.retryAfter, x.RetryAfter)
		if agg.cause == "" || x.Cause == CauseCredentials {
			agg.cause = x.Cause
		}
		if x.Cause == CauseCredentials || ctx.Err() != nil {
			break
		}
	}
	if rest := len(to) - sent - len(failed); rest > 0 {
		failed = append(failed, fmt.Sprintf("%d more were not tried", rest))
	}
	a.Status, a.Response = last.Status, last.Response
	if len(failed) == 0 {
		a.OK = true
		return a
	}
	list := strings.Join(failed, "; ")
	if sent > 0 {
		a.OK, a.Partial = true, partial(sent, len(to), failed)
		return a
	}
	agg.msg = sanitize(list, 2000)
	classify(&a, &agg)
	return a
}

// partial names the recipients that did not get a message others got.
func partial(sent, of int, errs []string) string {
	if sent == of || len(errs) == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d recipients did not get it: %s", of-sent, of, sanitize(strings.Join(errs, "; "), 2000))
}
