package cloudai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStoreAllowed(t *testing.T) {
	ok := [][2]string{{"GET", "/v1/billing/methods"}, {"POST", "/v1/store/pay"}, {"GET", "/v1/store/catalog"}}
	no := [][2]string{{"POST", "/v1/billing/methods"}, {"GET", "/v1/chat/completions"}, {"GET", "/v1/store/catalog/../../admin"},
		{"GET", "/v1/store/catalog?x=1"}, {"DELETE", "/v1/store/pay"}, {"GET", "/v1/billing/me/../keys"}}
	for _, c := range ok {
		if !StoreAllowed(c[0], c[1]) {
			t.Errorf("%s %s should be allowed", c[0], c[1])
		}
	}
	for _, c := range no {
		if StoreAllowed(c[0], c[1]) {
			t.Errorf("%s %s should be refused", c[0], c[1])
		}
	}
}

func TestStoreCall(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(202)
		w.Write([]byte(`{"status":"pending"}`))
	}))
	defer srv.Close()
	g := &Gateway{Base: srv.URL + "/v1", Token: func() string { return "tok" }}
	st, body, err := g.Store(context.Background(), "post", "/v1/store/pay", []byte(`{"item":"skin.carbon-pro"}`))
	if err != nil || st != 202 || string(body) != `{"status":"pending"}` {
		t.Fatalf("got %d %q %v", st, body, err)
	}
	if gotAuth != "Bearer tok" || gotPath != "/v1/store/pay" || gotBody != `{"item":"skin.carbon-pro"}` {
		t.Fatalf("request: %q %q %q", gotAuth, gotPath, gotBody)
	}
	if _, _, err := g.Store(context.Background(), "GET", "/v1/keys", nil); err == nil {
		t.Fatal("a path off the list must be refused")
	}
	g.Token = func() string { return "" }
	if st, _, err := g.Store(context.Background(), "GET", "/v1/billing/methods", nil); err == nil || st != 401 {
		t.Fatalf("signed out: %d %v", st, err)
	}
}
