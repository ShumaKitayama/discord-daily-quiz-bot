package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/api/idtoken"
)

const (
	aud   = "https://example.run.app/cron/tick"
	saOK  = "scheduler-runner@proj.iam.gserviceaccount.com"
	saBad = "attacker@proj.iam.gserviceaccount.com"
)

func validator(email string, verified bool, err error) TokenValidator {
	return func(_ context.Context, token, audience string) (*idtoken.Payload, error) {
		if err != nil {
			return nil, err
		}
		if audience != aud {
			return nil, errors.New("audience mismatch")
		}
		return &idtoken.Payload{Claims: map[string]any{"email": email, "email_verified": verified}}, nil
	}
}

func TestOIDCMiddleware(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	tests := []struct {
		name    string
		header  string
		disable bool
		v       TokenValidator
		want    int
	}{
		{"missing token", "", false, validator(saOK, true, nil), 401},
		{"invalid token", "Bearer x", false, validator("", false, errors.New("bad")), 401},
		{"wrong SA", "Bearer x", false, validator(saBad, true, nil), 403},
		{"unverified email", "Bearer x", false, validator(saOK, false, nil), 403},
		{"valid", "Bearer x", false, validator(saOK, true, nil), 200},
		{"disabled", "", true, validator(saOK, true, nil), 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := OIDCMiddleware(aud, saOK, tt.disable, tt.v, next)
			req := httptest.NewRequest(http.MethodPost, "/cron/tick", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("code = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}
