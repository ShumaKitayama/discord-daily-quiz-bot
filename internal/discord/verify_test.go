package discord

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyMiddleware(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h := VerifyMiddleware(pub, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	makeReq := func(ts, body string, tamper bool) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/interactions", strings.NewReader(body))
		sig := ed25519.Sign(priv, []byte(ts+body))
		if tamper {
			sig[0] ^= 0xff
		}
		req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(sig))
		req.Header.Set("X-Signature-Timestamp", ts)
		return req
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeReq("1700000000", `{"type":1}`, false))
	if rec.Code != 200 {
		t.Fatalf("valid sig: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeReq("1700000000", `{"type":1}`, true))
	if rec.Code != 401 {
		t.Fatalf("tampered sig: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/interactions", strings.NewReader(`{}`)))
	if rec.Code != 401 {
		t.Fatalf("missing headers: %d", rec.Code)
	}
}
