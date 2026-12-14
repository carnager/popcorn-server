package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebhookRetry(t *testing.T) {
	t.Setenv("POPCORN_WEBHOOK_SECRET", "secret")
	ids := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Popcorn-Delivery")
		mac := hmac.New(sha256.New, []byte("secret"))
		mac.Write([]byte(id + "\n{}"))
		if id == "" || r.Header.Get("X-Popcorn-Signature") != hex.EncodeToString(mac.Sum(nil)) {
			t.Error("bad signature")
		}
		ids <- id
		if len(ids) == 1 {
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	if err := sendWebhook(t.Context(), srv.URL, "event", "token", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || <-ids != <-ids {
		t.Fatal("delivery ID changed or wrong attempt count")
	}
}
