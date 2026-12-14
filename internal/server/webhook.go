package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func signWebhook(r *http.Request, body []byte, id string) {
	r.Header.Set("X-Popcorn-Delivery", id)
	if key := os.Getenv("POPCORN_WEBHOOK_SECRET"); key != "" {
		mac := hmac.New(sha256.New, []byte(key))
		fmt.Fprintln(mac, id)
		mac.Write(body)
		r.Header.Set("X-Popcorn-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
}

// Keep a single envelope across attempts. Missed notifications are also
// reconciled by the receiver's regular wanted poll after a server restart.
func sendWebhook(ctx context.Context, url, event, token string, body []byte) error {
	id := rand.Text()
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Popcorn-Event", event)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		signWebhook(req, body, id)
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			code := resp.StatusCode
			if code >= 200 && code < 300 {
				return nil
			}
			err = fmt.Errorf("webhook returned HTTP %d", code)
			if code < 500 && code != 408 && code != 429 {
				return err
			}
		}
		if attempt >= 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(1<<attempt) * 500 * time.Millisecond):
		}
	}
}
