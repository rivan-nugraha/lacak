package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testKey = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE"

func TestHealthz(t *testing.T) {
	response := httptest.NewRecorder()
	NewRouter(testKey).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK || response.Body.String() != `{"status":"ok"}` {
		t.Fatalf("unexpected health response: %d %s", response.Code, response.Body.String())
	}
}

func TestSyncAuthentication(t *testing.T) {
	for _, tt := range []struct {
		name       string
		auth       []string
		wantStatus int
	}{
		{"missing", nil, http.StatusUnauthorized},
		{"wrong", []string{"Bearer MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDA"}, http.StatusUnauthorized},
		{"wrong scheme", []string{"Basic " + testKey}, http.StatusUnauthorized},
		{"multiple headers", []string{"Bearer " + testKey, "Bearer " + testKey}, http.StatusUnauthorized},
		{"valid but unimplemented", []string{"Bearer " + testKey}, http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/v1/sync/changes", nil)
			for _, value := range tt.auth {
				request.Header.Add("Authorization", value)
			}
			response := httptest.NewRecorder()
			NewRouter(testKey).ServeHTTP(response, request)
			if response.Code != tt.wantStatus {
				t.Fatalf("got %d, want %d", response.Code, tt.wantStatus)
			}
		})
	}
}
