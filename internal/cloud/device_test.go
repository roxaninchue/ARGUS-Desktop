package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Sign in with a code: start, two "pending" polls, then the session.
func TestDeviceSignIn(t *testing.T) {
	var polls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/device/start":
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["client"] == "" {
				t.Error("no client name")
			}
			_, _ = w.Write([]byte(`{"device_code":"dev_x","user_code":"ABCD-EFGH","verification_uri":"https://e/device","verification_uri_complete":"https://e/device?code=ABCD-EFGH","interval":1,"expires_in":600}`))
		case "/v1/auth/device/poll":
			if atomic.AddInt32(&polls, 1) < 3 {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			_, _ = w.Write([]byte(`{"token":"tok","user":{"id":"u1","email":"lena@example.org"}}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d, err := c.DeviceStart(ctx, "Argus Desktop")
	if err != nil || d.UserCode != "ABCD-EFGH" {
		t.Fatalf("start: %+v %v", d, err)
	}
	s, err := c.DeviceWait(ctx, d, "Argus Desktop")
	if err != nil || s.Token != "tok" || s.User.Email != "lena@example.org" {
		t.Fatalf("wait: %+v %v", s, err)
	}
}

func TestDeviceDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"access_denied"}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL).DeviceWait(context.Background(), &DeviceCode{DeviceCode: "dev_x", Interval: 1}, "x")
	if err == nil || err.Error() != "the code was denied" {
		t.Fatalf("err: %v", err)
	}
}
