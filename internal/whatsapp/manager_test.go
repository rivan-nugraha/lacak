package whatsapp

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type fakeClient struct {
	channel chan whatsmeow.QRChannelItem
	groups  []*types.GroupInfo
	err     error
}

func (f *fakeClient) ConnectContext(context.Context) error { return nil }
func (f *fakeClient) Disconnect()                          {}
func (f *fakeClient) GetJoinedGroups(context.Context) ([]*types.GroupInfo, error) {
	return f.groups, f.err
}
func (f *fakeClient) GetQRChannel(context.Context) (<-chan whatsmeow.QRChannelItem, error) {
	return f.channel, nil
}

func TestPairingLifecycle(t *testing.T) {
	client := &fakeClient{channel: make(chan whatsmeow.QRChannelItem, 2)}
	m := newManager(context.Background(), client, false)
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("concurrent pairing: %v", err)
	}
	client.channel <- whatsmeow.QRChannelItem{Event: "code", Code: "synthetic", Timeout: time.Minute}
	waitState(t, m, "QR_READY")
	if qr, err := m.QR(); err != nil || qr != "synthetic" {
		t.Fatalf("unexpected QR: %q, %v", qr, err)
	}
	client.channel <- whatsmeow.QRChannelSuccess
	waitState(t, m, "CONNECTING")
	if _, err := m.QR(); !errors.Is(err, ErrQRUnavailable) {
		t.Fatalf("QR should be cleared after pairing: %v", err)
	}
	m.handleEvent(&events.Connected{})
	if m.Status().State != "CONNECTED" {
		t.Fatal("expected connected status")
	}
	if err := m.Start(); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("paired device started another pairing: %v", err)
	}
	m.handleEvent(&events.LoggedOut{})
	if err := m.Start(); !errors.Is(err, ErrRestartRequired) {
		t.Fatalf("logout should require restart: %v", err)
	}
}

func TestExpiredQRIsUnavailable(t *testing.T) {
	m := newManager(context.Background(), &fakeClient{}, false)
	t.Cleanup(func() { _ = m.Close() })
	m.handleQR(whatsmeow.QRChannelItem{Event: "code", Code: "synthetic", Timeout: -time.Second})
	if _, err := m.QR(); !errors.Is(err, ErrQRUnavailable) {
		t.Fatalf("expired QR must not be served: %v", err)
	}
}

func TestOpenSessionDatabase(t *testing.T) {
	m, err := Open(context.Background(), filepath.Join(t.TempDir(), "whatsapp.db"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Status().State != "UNPAIRED" {
		t.Fatalf("unexpected initial state: %s", m.Status().State)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestGroupsOnlyWhenConnected(t *testing.T) {
	client := &fakeClient{groups: []*types.GroupInfo{{
		JID:       types.NewJID("12345", types.GroupServer),
		GroupName: types.GroupName{Name: "Test group"},
	}}}
	m := newManager(context.Background(), client, false)
	t.Cleanup(func() { _ = m.Close() })
	if _, err := m.Groups(context.Background()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disconnected list: %v", err)
	}
	m.handleEvent(&events.Connected{})
	result, err := m.Groups(context.Background())
	if err != nil || len(result) != 1 || result[0].ID != "12345@g.us" || result[0].Name != "Test group" {
		t.Fatalf("unexpected groups: %+v, %v", result, err)
	}
	client.err = errors.New("provider failure")
	if _, err := m.Groups(context.Background()); err == nil {
		t.Fatal("provider failure must be returned")
	}
}

func waitState(t *testing.T, m *Manager, want string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if m.Status().State == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("state = %s, want %s", m.Status().State, want)
}
