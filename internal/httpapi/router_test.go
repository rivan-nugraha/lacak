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
	"time"

	"lacak/internal/config"
	"lacak/internal/repository"
	"lacak/internal/whatsapp"
)

var testKeys = config.APIKeys{
	Owner: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE",
	Sync:  "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDA",
}

func TestMessagePaginationAndGroupFiltering(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := repository.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	groups := repository.NewGroups(db)
	messages := repository.NewMessages(db)
	if err := groups.Add(ctx, "123@g.us"); err != nil {
		t.Fatal(err)
	}
	msg := repository.IncomingMessage{AccountID: "account", GroupID: "123@g.us", MessageID: "one", Sender: "sender", Timestamp: time.Unix(1, 0), Text: "report"}
	if err := messages.Save(ctx, msg); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = repository.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	groups = repository.NewGroups(db)
	messages = repository.NewMessages(db)
	if err := messages.Save(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.MessageID = "two"
	if err := messages.Save(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.GroupID = "456@g.us"
	msg.MessageID = "not-allowed"
	if err := messages.Save(ctx, msg); err != nil {
		t.Fatal(err)
	}
	router := NewRouter(testKeys, fakePairing{}, groups, messages)
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+testKeys.Owner)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	res := get("/v1/whatsapp/messages?limit=1")
	var page struct {
		Messages []repository.Message `json:"messages"`
		Next     string               `json:"next_cursor"`
		HasMore  bool                 `json:"has_more"`
	}
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].MessageID != "one" || !page.HasMore {
		t.Fatalf("first page: %d %s", res.Code, res.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/sync/messages?limit=1", nil)
	req.Header.Set("Authorization", "Bearer "+testKeys.Sync)
	syncRes := httptest.NewRecorder()
	router.ServeHTTP(syncRes, req)
	if syncRes.Code != http.StatusOK || syncRes.Body.String() != res.Body.String() {
		t.Fatalf("sync page differs: %d %s", syncRes.Code, syncRes.Body.String())
	}
	res = get("/v1/whatsapp/messages?limit=1&after=" + page.Next)
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Messages) != 1 || page.Messages[0].MessageID != "two" || page.HasMore {
		t.Fatalf("second page: %d %s", res.Code, res.Body.String())
	}
	for _, path := range []string{"/v1/whatsapp/messages?limit=0", "/v1/whatsapp/messages?limit=101", "/v1/whatsapp/messages?after=-1", "/v1/whatsapp/messages?after=1&after=2"} {
		if res := get(path); res.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d", path, res.Code)
		}
	}
	if err := groups.Remove(ctx, "123@g.us"); err != nil {
		t.Fatal(err)
	}
	res = get("/v1/whatsapp/messages")
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Messages) != 0 {
		t.Fatalf("removed group: %d %s", res.Code, res.Body.String())
	}
	syncRes = httptest.NewRecorder()
	router.ServeHTTP(syncRes, req)
	if syncRes.Code != http.StatusOK || json.Unmarshal(syncRes.Body.Bytes(), &page) != nil || len(page.Messages) != 0 {
		t.Fatalf("removed group in sync: %d %s", syncRes.Code, syncRes.Body.String())
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if res := get("/v1/whatsapp/messages"); res.Code != http.StatusInternalServerError {
		t.Fatalf("closed database: %d %s", res.Code, res.Body.String())
	}
}

func TestSyncPhotosAuthorizationAndScope(t *testing.T) {
	ctx := context.Background()
	db, err := repository.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := repository.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	groups := repository.NewGroups(db)
	msgs := repository.NewMessages(db)
	if err := groups.Add(ctx, "123@g.us"); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1000, 0)
	if err := msgs.Save(ctx, repository.IncomingMessage{AccountID: "a", GroupID: "123@g.us", MessageID: "report", Sender: "sender", Timestamp: at, Text: "report"}); err != nil {
		t.Fatal(err)
	}
	if err := msgs.SavePhoto(ctx, repository.IncomingPhoto{AccountID: "a", GroupID: "123@g.us", MessageID: "photo", Sender: "sender", Timestamp: at, MIME: "image/png", SHA256: "hash", Content: []byte("photo")}); err != nil {
		t.Fatal(err)
	}
	router := NewRouter(testKeys, fakePairing{}, groups, msgs)
	get := func(path, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	res := get("/v1/sync/photos", testKeys.Sync)
	var page struct {
		Photos []repository.Photo `json:"photos"`
	}
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Photos) != 1 {
		t.Fatalf("list photos: %d %s", res.Code, res.Body.String())
	}
	path := "/v1/sync/photos/" + page.Photos[0].ID + "/content"
	res = get(path, testKeys.Sync)
	if res.Code != http.StatusOK || res.Body.String() != "photo" || res.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("photo content: %d %s", res.Code, res.Body.String())
	}
	if res := get(path, "invalid"); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized photo access: %d", res.Code)
	}
	if res := get("/v1/sync/photos/not-a-uuid/content", testKeys.Sync); res.Code != http.StatusBadRequest {
		t.Fatalf("invalid photo ID: %d", res.Code)
	}
	if err := groups.Remove(ctx, "123@g.us"); err != nil {
		t.Fatal(err)
	}
	if res := get(path, testKeys.Sync); res.Code != http.StatusNotFound {
		t.Fatalf("removed photo access: %d", res.Code)
	}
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
func (f fakePairing) Unregister(clear func(context.Context) error) error {
	if f.err != nil {
		return f.err
	}
	return clear(context.Background())
}
func (f fakePairing) QR() (string, error) {
	if f.qr == "" {
		return "", whatsapp.ErrQRUnavailable
	}
	return f.qr, nil
}

func TestAuthorizationAndRoutes(t *testing.T) {
	router := NewRouter(testKeys, fakePairing{qr: "synthetic pairing data"}, nil, nil)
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
		{"sync cannot read messages", "GET", "/v1/whatsapp/messages", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot change groups", "POST", "/v1/whatsapp/groups/selected", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot unregister", "DELETE", "/v1/whatsapp/session", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot write", "POST", "/v1/sync/changes", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
		{"sync cannot write messages", "POST", "/v1/sync/messages", []string{"Bearer " + testKeys.Sync}, http.StatusForbidden},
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
		router := NewRouter(testKeys, fakePairing{err: tt.err}, nil, nil)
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
	router := NewRouter(testKeys, provider, repository.NewGroups(db), nil)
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
	router = NewRouter(testKeys, provider, repository.NewGroups(db), nil)
	response := request("GET", "/v1/whatsapp/groups/selected", "")
	var body struct {
		GroupIDs []string `json:"group_ids"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.GroupIDs) != 1 || body.GroupIDs[0] != "12345@g.us" {
		t.Fatalf("persisted groups: %d %s", response.Code, response.Body)
	}
	if response := request("DELETE", "/v1/whatsapp/session", ""); response.Code != 200 || !strings.Contains(response.Body.String(), `"restart_required":true`) {
		t.Fatalf("unregister: %d %s", response.Code, response.Body)
	}
	response = request("GET", "/v1/whatsapp/groups/selected", "")
	if response.Code != 200 || response.Body.String() != `{"group_ids":[]}` {
		t.Fatalf("groups after unregister: %d %s", response.Code, response.Body)
	}
	if response := request("POST", "/v1/whatsapp/groups/selected", `{"group_id":"12345@g.us"}`); response.Code != 200 {
		t.Fatalf("reselect: %d %s", response.Code, response.Body)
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
	router := NewRouter(testKeys, fakePairing{groupsErr: whatsapp.ErrNotConnected}, nil, nil)
	req := httptest.NewRequest("GET", "/v1/whatsapp/groups", nil)
	req.Header.Set("Authorization", "Bearer "+testKeys.Owner)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected status: %d", response.Code)
	}
}

func TestUnregisterErrors(t *testing.T) {
	ctx := context.Background()
	db, err := repository.Open(ctx, filepath.Join(t.TempDir(), "lacak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := repository.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		err  error
		want int
		body string
	}{
		{whatsapp.ErrNotConnected, http.StatusConflict, "whatsapp_not_connected"},
		{whatsapp.ErrClearGroups, http.StatusInternalServerError, `"unregister_attempted":false`},
		{whatsapp.ErrUnregister, http.StatusBadGateway, "unregister_outcome_unknown"},
	} {
		router := NewRouter(testKeys, fakePairing{err: tt.err}, repository.NewGroups(db), nil)
		request := httptest.NewRequest("DELETE", "/v1/whatsapp/session", nil)
		request.Header.Set("Authorization", "Bearer "+testKeys.Owner)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tt.want || !strings.Contains(response.Body.String(), tt.body) {
			t.Errorf("%v: got %d %s", tt.err, response.Code, response.Body)
		}
	}
}
