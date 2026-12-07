package httpapi

import (
	"bytes"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"lacak/internal/config"
	"lacak/internal/whatsapp"
)

var testKeys = config.APIKeys{
	Owner: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE",
	Sync:  "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDA",
}

type fakePairing struct {
	err error
	qr  string
}

func (f fakePairing) Start() error            { return f.err }
func (f fakePairing) Status() whatsapp.Status { return whatsapp.Status{State: "QR_READY"} }
func (f fakePairing) QR() (string, error) {
	if f.qr == "" {
		return "", whatsapp.ErrQRUnavailable
	}
	return f.qr, nil
}

func TestAuthorizationAndRoutes(t *testing.T) {
	router := NewRouter(testKeys, fakePairing{qr: "synthetic pairing data"})
	for _, tt := range []struct {
		name, method, path string
		auth               []string
		want               int
	}{
		{"health public", "GET", "/healthz", nil, http.StatusOK},
		{"missing key", "POST", "/v1/whatsapp/pairing", nil, http.StatusUnauthorized},
		{"wrong key", "GET", "/v1/whatsapp/pairing", []string{"Bearer invalid"}, http.StatusUnauthorized},
		{"duplicate header", "GET", "/v1/whatsapp/pairing", []string{"Bearer " + testKeys.Owner, "Bearer " + testKeys.Owner}, http.StatusUnauthorized},
		{"sync cannot start pairing", "POST", "/v1/whatsapp/pairing", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot see qr", "GET", "/v1/whatsapp/pairing/qr", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot write", "POST", "/v1/sync/changes", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync future read", "GET", "/v1/sync/changes", []string{"Bearer " + testKeys.Sync}, http.StatusNotFound},
		{"sync cannot access unknown route", "GET", "/v1/other", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"owner starts pairing", "POST", "/v1/whatsapp/pairing", []string{"Bearer " + testKeys.Owner}, http.StatusAccepted},
		{"owner reads status", "GET", "/v1/whatsapp/pairing", []string{"Bearer " + testKeys.Owner}, http.StatusOK},
		{"owner reads qr", "GET", "/v1/whatsapp/pairing/qr", []string{"Bearer " + testKeys.Owner}, http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			for _, value := range tt.auth {
				request.Header.Add("Authorization", value)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Fatalf("got %d, want %d", response.Code, tt.want)
			}
			if tt.path != "/healthz" && response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("API response must not be cached")
			}
			if tt.name == "owner reads qr" {
				if response.Header().Get("Content-Type") != "image/png" {
					t.Fatal("QR must be a PNG")
				}
				if _, err := png.Decode(bytes.NewReader(response.Body.Bytes())); err != nil {
					t.Fatalf("invalid QR PNG: %v", err)
				}
			}
		})
	}
}

func TestPairingErrors(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want int
	}{
		{whatsapp.ErrRateLimited, http.StatusTooManyRequests},
		{whatsapp.ErrAlreadyStarted, http.StatusConflict},
		{whatsapp.ErrRestartRequired, http.StatusConflict},
		{errors.New("other"), http.StatusInternalServerError},
	} {
		router := NewRouter(testKeys, fakePairing{err: tt.err})
		request := httptest.NewRequest("POST", "/v1/whatsapp/pairing", nil)
		request.Header.Set("Authorization", "Bearer "+testKeys.Owner)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tt.want {
			t.Errorf("%v: got %d, want %d", tt.err, response.Code, tt.want)
		}
	}
}
