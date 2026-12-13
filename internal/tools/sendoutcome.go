package tools

// Argus_Loop.md, Check: an Unknown outcome (a timeout, a 502 on a send or a charge) is never retried. Escalate and
// treat the step as possibly done. http_request is the general way the model sends to an API, so it is where
// that holds in code: a POST or PATCH whose answer never came, or came back as a gateway error, says so in its
// result, and the same request again within an hour waits for the user's yes on a card that Autopilot doesn't
// answer. An Idempotency-Key header makes a repeat safe, so a request that carries one is let through.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// unknownWindow is how long a send with an unknown outcome blocks the same send.
const unknownWindow = time.Hour

var unknownSends = struct {
	sync.Mutex
	at map[[32]byte]time.Time
}{at: map[[32]byte]time.Time{}}

// nowFn is the clock the window reads (a test sets it).
var nowFn = time.Now

// repeatUnsafe is true for a method that can take effect twice when sent twice, without an idempotency key.
func repeatUnsafe(method string, h http.Header) bool {
	if method != "POST" && method != "PATCH" {
		return false
	}
	return h.Get("Idempotency-Key") == "" && h.Get("X-Idempotency-Key") == ""
}

func sendKey(method, url, body string) [32]byte {
	return sha256.Sum256([]byte(method + "\x00" + url + "\x00" + body))
}

// unknownOutcome says whether a send's result leaves it unsettled: the request may have reached the server and
// done its work, but no answer says so. A refused connection or a failed DNS lookup never left this computer.
func unknownOutcome(err error, status int) bool {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return true // stopped while waiting: it may have arrived
		}
		var dns *net.DNSError
		if errors.As(err, &dns) {
			return false
		}
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return false
		}
		// A failed TLS handshake or certificate check ends before the request is written.
		var cert *tls.CertificateVerificationError
		var unknownCA x509.UnknownAuthorityError
		var host x509.HostnameError
		var invalid x509.CertificateInvalidError
		var alert tls.AlertError
		var rec tls.RecordHeaderError
		if errors.As(err, &cert) || errors.As(err, &unknownCA) || errors.As(err, &host) || errors.As(err, &invalid) ||
			errors.As(err, &alert) || errors.As(err, &rec) || strings.Contains(strings.ToLower(err.Error()), "tls handshake") || strings.Contains(err.Error(), "tls: handshake") {
			return false
		}
		return true
	}
	return status == 500 || status == 502 || status == 504 || status == 524
}

// unknownNote is the line that goes under the result of a send whose outcome is unknown.
func unknownNote(method, url string) string {
	return fmt.Sprintf("\n\nUnknown outcome: this %s to %s may have taken effect even though no success came back. Don't send it again. Check by another path (read the resource back, look for the sent item) or tell the user it is possibly done.", method, url)
}

// markUnknown records a send whose outcome is unknown, and drops records past the window.
func markUnknown(method, url, body string) {
	unknownSends.Lock()
	now := nowFn()
	for k, t := range unknownSends.at {
		if now.Sub(t) > unknownWindow {
			delete(unknownSends.at, k)
		}
	}
	unknownSends.at[sendKey(method, url, body)] = now
	unknownSends.Unlock()
}

// recentUnknown is how long ago the same send had an unknown outcome, inside the window.
func recentUnknown(method, url, body string) (time.Duration, bool) {
	unknownSends.Lock()
	defer unknownSends.Unlock()
	k := sendKey(method, url, body)
	t, ok := unknownSends.at[k]
	if !ok {
		return 0, false
	}
	ago := nowFn().Sub(t)
	if ago > unknownWindow {
		delete(unknownSends.at, k)
		return 0, false
	}
	return ago, true
}

// settleUnknown forgets a send once a repeat the user approved came back with an answer.
func settleUnknown(method, url, body string) {
	unknownSends.Lock()
	delete(unknownSends.at, sendKey(method, url, body))
	unknownSends.Unlock()
}

// repeatAllowed asks the user before sending again a request whose last outcome is unknown. It uses Approve,
// which Autopilot never answers, and falls back to Confirm. No way to ask is a no.
func repeatAllowed(e *Env, method, url string, ago time.Duration) bool {
	title := "Send this again?"
	detail := fmt.Sprintf("%s %s\nThe same request %s ago got no clear answer, so it may already have gone through. Sending it again could do it twice.", method, url, roundAgo(ago))
	if e != nil && e.Secrets != nil {
		detail = e.Secrets.ScrubAll(detail) // the url has its secrets filled in by now
	}
	if e != nil && e.Approve != nil {
		return e.Approve(title, detail)
	}
	if e != nil && e.Confirm != nil {
		return e.Confirm(title, detail)
	}
	return false
}

func roundAgo(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	m := int(d / time.Minute)
	if m == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", m)
}

// notResent is the result when the user said no (or nobody could be asked).
func notResent(method, url string) string {
	return strings.TrimSpace(fmt.Sprintf("Not run: the same %s to %s had an unknown outcome within the last hour and may already have taken effect, and the user didn't approve sending it again. Check whether it went through by another path, or report it as possibly done.", method, url))
}
