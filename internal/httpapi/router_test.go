package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lacak/internal/config"
	"lacak/internal/repository"
	"lacak/internal/whatsapp"
)

var testKeys = config.APIKeys{
	Owner: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE",
	Sync:  "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDA",
}

type fakePairing struct {
	err       error
	qr        string
	groups    []whatsapp.Group
	groupsErr error
}

func (f fakePairing) Start() error            { return f.err }
func (f fakePairing) Status() whatsapp.Status { return whatsapp.Status{State: "QR_READY"} }
func (f fakePairing) Groups(context.Context) ([]whatsapp.Group, error) {
	return f.groups, f.groupsErr
}
func (f fakePairing) QR() (string, error) {
	if f.qr == "" {
		return "", whatsapp.ErrQRUnavailable
	}
	return f.qr, nil
}

func TestAuthorizationAndRoutes(t *testing.T) {
	router := NewRouter(testKeys, fakePairing{qr: "synthetic pairing data"}, nil)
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
		{"sync cannot list groups", "GET", "/v1/whatsapp/groups", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot change groups", "POST", "/v1/whatsapp/groups/selected", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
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
		router := NewRouter(testKeys, fakePairing{err: tt.err}, nil)
		request := httptest.NewRequest("POST", "/v1/whatsapp/pairing", nil)
		request.Header.Set("Authorization", "Bearer "+testKeys.Owner)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tt.want {
			t.Errorf("%v: got %d, want %d", tt.err, response.Code, tt.want)
		}
	}
}

func TestGroupSelectionAndPersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "lacak.db")
	db, err := repository.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	provider := fakePairing{groups: []whatsapp.Group{{ID: "12345@g.us", Name: "Test group"}}}
	router := NewRouter(testKeys, provider, repository.NewGroups(db))
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testKeys.Owner)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	if response := request("GET", "/v1/whatsapp/groups", ""); response.Code != 200 || !strings.Contains(response.Body.String(), "12345@g.us") {
		t.Fatalf("group list: %d %s", response.Code, response.Body)
	}
	for _, tt := range []struct {
		body string
		want int
	}{
		{`{"group_id":"12345@g.us"}`, 200},
		{`{"group_id":"12345@g.us"}`, 200},
		{`{"group_id":"99999@g.us"}`, 404},
		{`{"group_id":"12345@s.whatsapp.net"}`, 400},
		{`{"group_id":"12345@g.us","unexpected":true}`, 400},
		{`{"group_id":"12345@g.us"} {}`, 400},
	} {
		response := request("POST", "/v1/whatsapp/groups/selected", tt.body)
		if response.Code != tt.want {
			t.Fatalf("POST %s: %d %s", tt.body, response.Code, response.Body)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = repository.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router = NewRouter(testKeys, provider, repository.NewGroups(db))
	response := request("GET", "/v1/whatsapp/groups/selected", "")
	var body struct {
		GroupIDs []string `json:"group_ids"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.GroupIDs) != 1 || body.GroupIDs[0] != "12345@g.us" {
		t.Fatalf("persisted groups: %d %s", response.Code, response.Body)
	}
	if response := request("DELETE", "/v1/whatsapp/groups/selected/12345@g.us", ""); response.Code != 204 {
		t.Fatalf("delete: %d %s", response.Code, response.Body)
	}
	response = request("GET", "/v1/whatsapp/groups/selected", "")
	if response.Code != 200 || response.Body.String() != `{"group_ids":[]}` {
		t.Fatalf("after delete: %d %s", response.Code, response.Body)
	}
}

func TestGroupsUnavailable(t *testing.T) {
	router := NewRouter(testKeys, fakePairing{groupsErr: whatsapp.ErrNotConnected}, nil)
	req := httptest.NewRequest("GET", "/v1/whatsapp/groups", nil)
	req.Header.Set("Authorization", "Bearer "+testKeys.Owner)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected status: %d", response.Code)
	}
}
