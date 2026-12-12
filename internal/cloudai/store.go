package cloudai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
)

// Add-ons Store (frontend/dist/store.js, docs/STORE.md). The Store pays the same way the website does: the
// gateway's payment methods (mobile money, bank transfer), the user sends the amount and submits the reference,
// and the add-on unlocks once the payment is confirmed. The frontend reaches the gateway only through this call,
// with the signed-in account's token, and only on these paths.
var storePaths = []struct{ method, prefix string }{
	{"GET", "/v1/billing/methods"},
	{"GET", "/v1/billing/me"},
	{"GET", "/v1/store/catalog"},
	{"GET", "/v1/store/entitlements"},
	{"POST", "/v1/store/pay"},
	{"POST", "/v1/store/install"},
	{"POST", "/v1/store/uninstall"},
}

// StoreAllowed reports whether the Store may make this call.
func StoreAllowed(method, path string) bool {
	if strings.Contains(path, "..") || strings.ContainsAny(path, "?#\\ ") {
		return false
	}
	for _, p := range storePaths {
		if method == p.method && path == p.prefix {
			return true
		}
	}
	return false
}

// Store makes one Store call to the gateway and returns the status and body (at most 1 MB).
func (g *Gateway) Store(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if !StoreAllowed(method, path) {
		return 0, nil, errors.New("not a Store call: " + method + " " + path)
	}
	tok := ""
	if g.Token != nil {
		tok = g.Token()
	}
	if tok == "" {
		return 401, nil, errors.New("signed out")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	url := strings.TrimSuffix(strings.TrimRight(g.Base, "/"), "/v1") + path
	var rd io.Reader
	if method == "POST" {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", brand.NAME+"-Desktop")
	hc := g.HC
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, b, err
}
