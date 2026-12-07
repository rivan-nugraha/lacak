package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"lacak/internal/repository"
)

var (
	ErrAlreadyStarted  = errors.New("pairing already active or account already paired")
	ErrRateLimited     = errors.New("pairing requests are too frequent")
	ErrRestartRequired = errors.New("restart required before pairing again")
	ErrQRUnavailable   = errors.New("QR code is not available")
	ErrNotConnected    = errors.New("WhatsApp is not connected")
	ErrUnregistering   = errors.New("unregister already in progress")
	ErrClearGroups     = errors.New("could not clear selected groups")
	ErrUnregister      = errors.New("unregister outcome unknown")
)

type client interface {
	ConnectContext(context.Context) error
	Disconnect()
	GetQRChannel(context.Context) (<-chan whatsmeow.QRChannelItem, error)
	GetJoinedGroups(context.Context) ([]*types.GroupInfo, error)
	Logout(context.Context) error
}

type Status struct {
	State     string     `json:"state"`
	ExpiresAt *time.Time `json:"qr_expires_at,omitempty"`
	ErrorCode string     `json:"error_code,omitempty"`
}

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m *Manager) Groups(ctx context.Context) ([]Group, error) {
	m.mu.Lock()
	connected := !m.closed && !m.unregistering && m.state == "CONNECTED"
	m.mu.Unlock()
	if !connected {
		return nil, ErrNotConnected
	}
	infos, err := m.client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("get joined WhatsApp groups: %w", err)
	}
	groups := make([]Group, 0, len(infos))
	for _, info := range infos {
		groups = append(groups, Group{ID: info.JID.String(), Name: info.Name})
	}
	return groups, nil
}

type Manager struct {
	mu              sync.Mutex
	client          client
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	state           string
	errorCode       string
	qr              string
	expiresAt       time.Time
	lastAttempt     time.Time
	paired          bool
	restartRequired bool
	closed          bool
	unregistering   bool
	closeStore      func() error
}

func Open(ctx context.Context, path string, messages *repository.Messages) (*Manager, error) {
	db, err := repository.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open WhatsApp session database: %w", err)
	}
	container := sqlstore.NewWithDB(db, "sqlite3", nil)
	if err := container.Upgrade(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade WhatsApp session database: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load WhatsApp session: %w", err)
	}
	wa := whatsmeow.NewClient(device, nil)
	wa.InitialAutoReconnect = device.ID != nil
	manager := newManager(ctx, wa, device.ID != nil)
	manager.closeStore = container.Close
	wa.AddEventHandler(manager.handleEvent)
	receiver := &messageReceiver{store: messages, wa: wa, ctx: manager.ctx}
	wa.AddEventHandlerWithSuccessStatus(receiver.handle)
	if manager.paired {
		manager.state = "CONNECTING"
		manager.wg.Add(1)
		go manager.reconnect()
	}
	return manager, nil
}

func newManager(ctx context.Context, cli client, paired bool) *Manager {
	lifetime, cancel := context.WithCancel(ctx)
	return &Manager{client: cli, ctx: lifetime, cancel: cancel, state: "UNPAIRED", paired: paired}
}

func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.restartRequired {
		return ErrRestartRequired
	}
	if m.unregistering {
		return ErrUnregistering
	}
	if m.paired || m.state == "CONNECTING" || m.state == "QR_READY" {
		return ErrAlreadyStarted
	}
	if time.Since(m.lastAttempt) < 10*time.Second {
		return ErrRateLimited
	}
	m.lastAttempt = time.Now()
	m.state = "CONNECTING"
	m.errorCode = ""
	m.qr = ""
	m.expiresAt = time.Time{}
	m.wg.Add(1)
	go m.pair()
	return nil
}

func (m *Manager) pair() {
	defer m.wg.Done()
	channel, err := m.client.GetQRChannel(m.ctx)
	if err != nil {
		m.fail("PAIRING_SETUP_FAILED", err)
		return
	}
	if err := m.client.ConnectContext(m.ctx); err != nil {
		m.fail("CONNECTION_FAILED", err)
		return
	}
	for {
		select {
		case <-m.ctx.Done():
			return
		case item, ok := <-channel:
			if !ok {
				m.mu.Lock()
				if !m.paired && (m.state == "CONNECTING" || m.state == "QR_READY") {
					m.state = "FAILED"
					m.errorCode = "PAIRING_CHANNEL_CLOSED"
					m.qr = ""
					m.restartRequired = true
				}
				m.mu.Unlock()
				return
			}
			m.handleQR(item)
			if item.Event != whatsmeow.QRChannelEventCode {
				if item.Event != "success" {
					m.client.Disconnect()
				}
				return
			}
		}
	}
}

func (m *Manager) reconnect() {
	defer m.wg.Done()
	if err := m.client.ConnectContext(m.ctx); err != nil && m.ctx.Err() == nil {
		m.fail("CONNECTION_FAILED", err)
	}
}

func (m *Manager) handleQR(item whatsmeow.QRChannelItem) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.unregistering || m.restartRequired {
		return
	}
	switch item.Event {
	case whatsmeow.QRChannelEventCode:
		m.qr = item.Code
		m.expiresAt = time.Now().Add(item.Timeout)
		m.state = "QR_READY"
	case "success":
		m.qr = ""
		m.expiresAt = time.Time{}
		m.paired = true
		if m.state != "CONNECTED" {
			m.state = "CONNECTING"
		}
	default:
		m.qr = ""
		m.expiresAt = time.Time{}
		m.state = "FAILED"
		m.errorCode = "PAIRING_FAILED"
		m.restartRequired = true
		log.Printf("WhatsApp pairing ended: %s", item.Event)
	}
}

func (m *Manager) handleEvent(event any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.restartRequired {
		return
	}
	switch event.(type) {
	case *events.Connected:
		m.paired = true
		m.state = "CONNECTED"
		m.errorCode = ""
		m.qr = ""
	case *events.Disconnected:
		if m.paired {
			m.state = "DISCONNECTED"
		}
	case *events.LoggedOut:
		m.paired = false
		m.restartRequired = true
		m.state = "LOGGED_OUT"
		m.errorCode = "RESTART_REQUIRED"
		m.qr = ""
	case *events.ConnectFailure:
		m.state = "FAILED"
		m.errorCode = "CONNECTION_FAILED"
		m.qr = ""
	}
}

func (m *Manager) Unregister(clearGroups func(context.Context) error) error {
	m.mu.Lock()
	if m.closed || m.restartRequired {
		m.mu.Unlock()
		return ErrRestartRequired
	}
	if m.unregistering {
		m.mu.Unlock()
		return ErrUnregistering
	}
	if !m.paired || m.state != "CONNECTED" {
		m.mu.Unlock()
		return ErrNotConnected
	}
	m.unregistering = true
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()

	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
	defer cancel()
	if err := clearGroups(ctx); err != nil {
		m.mu.Lock()
		m.unregistering = false
		m.mu.Unlock()
		log.Print("clear selected groups before unregister failed")
		return ErrClearGroups
	}
	err := m.client.Logout(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unregistering = false
	m.restartRequired = true
	m.qr = ""
	m.expiresAt = time.Time{}
	if err != nil {
		m.state = "FAILED"
		m.errorCode = "UNREGISTER_OUTCOME_UNKNOWN"
		log.Print("WhatsApp unregister failed; outcome may be unknown")
		return ErrUnregister
	}
	m.paired = false
	m.state = "LOGGED_OUT"
	m.errorCode = "RESTART_REQUIRED"
	return nil
}

func (m *Manager) fail(code string, err error) {
	if m.ctx.Err() != nil {
		return
	}
	log.Printf("WhatsApp %s: %v", code, err)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.state = "FAILED"
		m.errorCode = code
		m.qr = ""
		if !m.paired {
			m.restartRequired = true
		}
	}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := Status{State: m.state, ErrorCode: m.errorCode}
	if m.state == "QR_READY" && time.Now().Before(m.expiresAt) {
		expiry := m.expiresAt.UTC()
		status.ExpiresAt = &expiry
	} else if m.state == "QR_READY" {
		status.State = "CONNECTING"
	}
	return status
}

func (m *Manager) QR() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != "QR_READY" || m.qr == "" || !time.Now().Before(m.expiresAt) {
		return "", ErrQRUnavailable
	}
	return m.qr, nil
}

func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.qr = ""
	m.cancel()
	m.mu.Unlock()
	m.client.Disconnect()
	m.wg.Wait()
	if m.closeStore != nil {
		return m.closeStore()
	}
	return nil
}
