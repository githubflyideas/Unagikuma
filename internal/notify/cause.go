package notify

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strings"
	"syscall"
)

// Causes say in one word why a delivery failed, so that the console can
// name it and what to do about it in the reader's language. The service's
// own words stay in the error beside it.
const (
	CauseCredentials = "credentials" // the service refused the key, token or password
	CauseGone        = "gone"        // the webhook, robot or address does not exist (any more)
	CauseSecurity    = "security"    // a robot's own rules: signature, keyword, allowed addresses
	CauseRecipient   = "recipient"   // nobody by that number, chat or address
	CauseRefused     = "refused"     // the service does not take the message or a setting
	CauseQuota       = "quota"       // the balance or the plan's allowance is used up
	CauseRate        = "rate"        // too many messages in a short time
	CauseService     = "service"     // the service itself is failing
	CauseTimeout     = "timeout"     // no answer in time
	CauseConnect     = "connect"     // the connection was refused or broke
	CauseName        = "name"        // the host name does not resolve
	CauseCertificate = "certificate" // its certificate is not accepted
	CauseProxy       = "proxy"       // the proxy did not take the request
	CauseRedirect    = "redirect"    // the address sends us elsewhere, which is not followed
	CauseReply       = "reply"       // the answer does not say that the message was taken
)

// What services write when they refuse something, in the languages their
// replies come in. A key named together with a fault is the key's fault.
var (
	keyWords = `(?:api|app|access|auth|integration|routing|service|server|client|device|send|push)?[ _-]?(?:keys?\b|token|sid\b|secret)|appsid|access ?key|secret ?id|credentials?|pass ?words?|passwd|login|user ?name|密钥|令牌|密码|口令|用户名|错误的Key|clef|has[łl]o|tenant`
	badWords = `invalid|incorrect|wrong|missing|not valid|not accepted|not found|could not find|unknown|expired|revoked|required|does not exist|not exist|not a valid|neither|fail|bad|mismatch|DoesNotMatch|nieprawid|incorrecte|错误|不正确|无效|不存在|失败|过期`

	credentialRe = regexp.MustCompile(`(?i)(?:` + keyWords + `).{0,60}?(?:` + badWords + `)|(?:` + badWords + `).{0,60}?(?:` + keyWords + `)|unauthori[sz]ed|authori[sz]e error|not authori[sz]ed|authentication (?:fail|required|error)|invalid[ _]client|invalid[ _]grant|InvalidUser|AuthFailure|认证失败|鉴权失败|Token验证失败|user does not exist or user not active`)
	quotaRe      = regexp.MustCompile(`(?i)balance|insufficient|not enough|out of (?:credit|service)|credit limit|quota|(?:daily|monthly) limit|OUT[ _]OF[ _]SERVICE|payment required|余额|欠费|额度`)
	deviceRe     = regexp.MustCompile(`(?i)registration[ _-]?token|not ?registered|unregistered`)
	recipientRe  = regexp.MustCompile(`(?i)chat not found|(?:user|recipient|channel|room|group|number|destination|subscriber)s? (?:is |are |was |were )?(?:not found|unknown|invalid|blocked|unavailable|rejected|does not exist)|(?:invalid|unknown|no such|incorrect) (?:user|recipient|channel|room|group|phone|number|destination|chat)|bot was blocked|for users (?:without|from)|to this user|号码|手机号|用户不存在|群不存在|好友不存在`)
	rateRe       = regexp.MustCompile(`(?i)too many|rate ?limit|too fast|RequestLimitExceeded|BUSINESS[ _]LIMIT|limit[ _]control|频率|频繁|限流`)
)

// causeOf names the cause of a reply: its status, and the service's words
// where they say more than the status does.
func causeOf(status int, text string) string {
	switch {
	case status == http.StatusTooManyRequests:
		return CauseRate
	case status == http.StatusPaymentRequired:
		return CauseQuota
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		return CauseTimeout
	case status == http.StatusProxyAuthRequired:
		return CauseProxy
	case status >= 500:
		return CauseService
	case status >= 300 && status < 400:
		return CauseRedirect
	case status == http.StatusUnauthorized:
		return CauseCredentials
	}
	text = strings.ReplaceAll(text, "_", " ")
	switch {
	case deviceRe.MatchString(text):
		return CauseRecipient
	case credentialRe.MatchString(text):
		return CauseCredentials
	case quotaRe.MatchString(text):
		return CauseQuota
	case rateRe.MatchString(text):
		return CauseRate
	case recipientRe.MatchString(text):
		return CauseRecipient
	}
	switch status {
	case http.StatusForbidden:
		return CauseCredentials
	case http.StatusNotFound, http.StatusGone:
		return CauseGone
	}
	return CauseRefused
}

// netCause names why a service was not reached.
func netCause(err error) string {
	var (
		dns  *net.DNSError
		ue   *url.Error
		op   *net.OpError
		unk  x509.UnknownAuthorityError
		host x509.HostnameError
		inv  x509.CertificateInvalidError
		cv   *tls.CertificateVerificationError
		rec  tls.RecordHeaderError
		al   tls.AlertError
	)
	switch {
	case err == nil:
		return ""
	case strings.Contains(err.Error(), "proxyconnect") || strings.Contains(err.Error(), "socks connect"):
		return CauseProxy
	case errors.As(err, &ue) && isStatusText(ue.Err.Error()):
		return CauseProxy
	case errors.As(err, &op) && op.Op == "proxyconnect":
		return CauseProxy
	case errors.As(err, &dns):
		if dns.IsTimeout {
			return CauseTimeout
		}
		return CauseName
	case errors.As(err, &cv), errors.As(err, &unk), errors.As(err, &host), errors.As(err, &inv), errors.As(err, &rec), errors.As(err, &al):
		return CauseCertificate
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return CauseTimeout
	case errors.As(err, &ue) && ue.Timeout(), errors.As(err, &op) && op.Timeout():
		return CauseTimeout
	}
	return CauseConnect
}

// smtpCause names what a mail server's answer means (RFC 5321, 4954).
func smtpCause(err error) string {
	var te *textproto.Error
	if !errors.As(err, &te) {
		return netCause(err)
	}
	switch te.Code {
	case 530, 534, 535, 538, 454:
		return CauseCredentials
	case 550, 551, 553:
		if recipientRe.MatchString(te.Msg) {
			return CauseRecipient
		}
		return CauseRefused
	case 421, 450, 451:
		if rateRe.MatchString(te.Msg) {
			return CauseRate
		}
		return CauseService
	case 452, 552:
		return CauseQuota
	}
	return causeOf(0, te.Msg)
}

// unreached is the failure of a request that got no answer. It is never
// final: the service may be back a moment later.
func unreached(err error) *failure {
	return &failure{msg: shortNetError(err), cause: netCause(err)}
}
