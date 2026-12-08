package whatsapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waHistorySync "go.mau.fi/whatsmeow/proto/waHistorySync"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"lacak/internal/repository"
)

func TestMessageCaptureAndDeduplication(t *testing.T) {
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
	group := types.NewJID("123", types.GroupServer)
	if err := groups.Add(ctx, group.String()); err != nil {
		t.Fatal(err)
	}
	account := types.NewJID("101", types.DefaultUserServer)
	receiver := messageReceiver{store: msgs, wa: &whatsmeow.Client{Store: &store.Device{ID: &account}}, ctx: ctx}
	msg := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: group, Sender: types.NewJID("102", types.HiddenUserServer), IsGroup: true},
			ID:            "same-message", Timestamp: time.Unix(1000, 0),
		},
		Message: &waE2E.Message{Conversation: proto.String("LAPORAN CEPAT KONDISI WILAYAH\nPukul: 08.00")},
	}
	if !receiver.handle(msg) || !receiver.handle(msg) {
		t.Fatal("message handler failed")
	}
	historyMessage := &waWeb.WebMessageInfo{
		Key:              &waCommon.MessageKey{ID: proto.String("same-message"), Participant: proto.String("102@lid")},
		MessageTimestamp: proto.Uint64(1000),
		Message:          msg.Message,
	}
	history := &events.HistorySync{Data: &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{
		{ID: proto.String(group.String()), Messages: []*waHistorySync.HistorySyncMsg{{Message: historyMessage}}},
		{ID: proto.String("456@g.us"), Messages: []*waHistorySync.HistorySyncMsg{{Message: historyMessage}}},
	}}}
	if !receiver.handle(history) {
		t.Fatal("history handler failed")
	}
	historyMessage.Key.ID = proto.String("history-only")
	if !receiver.handle(history) {
		t.Fatal("history-only handler failed")
	}
	msg.Info.Chat = types.NewJID("456", types.GroupServer)
	msg.Info.ID = "other-group"
	if !receiver.handle(msg) {
		t.Fatal("unselected group failed")
	}
	msg.Info.Chat = group
	msg.Info.ID = "non-report"
	msg.Message.Conversation = proto.String("Percakapan biasa")
	if !receiver.handle(msg) {
		t.Fatal("ordinary message failed")
	}
	msg.Info.ID = "caption"
	msg.Message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("• Kecamatan: A\n• Kelurahan: B\n• Status Kondisi: AMAN")}}
	if !receiver.handle(msg) {
		t.Fatal("caption failed")
	}
	msg.Info.ID = "view-once"
	msg.IsViewOnce = true
	if !receiver.handle(msg) {
		t.Fatal("view-once message failed")
	}
	msg.IsViewOnce = false
	msg.Info.ID = "too-large"
	msg.Message = &waE2E.Message{Conversation: proto.String("LAPORAN CEPAT KONDISI WILAYAH\n" + strings.Repeat("x", 20001))}
	if !errors.Is(receiver.message(msg), errReportTooLarge) {
		t.Fatal("oversized report must return the size error")
	}
	if !receiver.handle(msg) {
		t.Fatal("oversized message should be rejected without retry")
	}
	title := "LAPORAN CEPAT KONDISI WILAYAH\n"
	msg.Info.ID = "at-limit"
	msg.Message.Conversation = proto.String(title + strings.Repeat("x", 20000-len(title)))
	if !receiver.handle(msg) {
		t.Fatal("report at the size limit should be accepted")
	}
	got, _, _, err := msgs.List(ctx, 0, 10)
	if err != nil || len(got) != 4 || got[0].MessageID != "same-message" || got[1].MessageID != "history-only" || got[2].MessageID != "caption" || got[3].MessageID != "at-limit" {
		t.Fatalf("unexpected messages: %v, %v", got, err)
	}
	if err := groups.Remove(ctx, group.String()); err != nil {
		t.Fatal(err)
	}
	got, _, _, err = msgs.List(ctx, 0, 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("removed group must not be readable: %v, %v", got, err)
	}
}

type failingMessageStore struct{ selected bool }

func (s failingMessageStore) IsSelected(context.Context, string) (bool, error) {
	if s.selected {
		return true, nil
	}
	return false, errors.New("db failure")
}
func (failingMessageStore) Save(context.Context, repository.IncomingMessage) error {
	return errors.New("db failure")
}
func (failingMessageStore) PhotoKnown(context.Context, string, string, string) (bool, error) {
	return false, errors.New("db failure")
}
func (failingMessageStore) HasPhotoCandidate(context.Context, repository.IncomingPhoto) (bool, error) {
	return false, errors.New("db failure")
}
func (failingMessageStore) SavePhoto(context.Context, repository.IncomingPhoto) error {
	return errors.New("db failure")
}

func TestMessageStorageFailure(t *testing.T) {
	account := types.NewJID("101", types.DefaultUserServer)
	receiver := messageReceiver{store: failingMessageStore{}, wa: &whatsmeow.Client{Store: &store.Device{ID: &account}}, ctx: context.Background()}
	msg := &events.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{
			Chat: types.NewJID("123", types.GroupServer), Sender: types.NewJID("102", types.DefaultUserServer), IsGroup: true,
		}, ID: "id", Timestamp: time.Unix(1, 0)},
		Message: &waE2E.Message{Conversation: proto.String("LAPORAN CEPAT KONDISI WILAYAH")},
	}
	if receiver.handle(msg) {
		t.Fatal("storage failure must not report success")
	}
	receiver.store = failingMessageStore{selected: true}
	if receiver.handle(msg) {
		t.Fatal("insert failure must not report success")
	}
}

func TestPhotoReceptionAndSenderName(t *testing.T) {
	ctx := context.Background()
	db, err := repository.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("streaming limit", func(t *testing.T) {
		file, err := os.CreateTemp(t.TempDir(), "photo")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		dst := &boundedFile{File: file, limit: 16}
		source := io.TeeReader(bytes.NewReader(make([]byte, 17)), io.Discard)
		if _, err := io.Copy(dst, source); err == nil {
			t.Fatal("streaming beyond the limit must fail")
		}
		info, err := file.Stat()
		if err != nil || info.Size() > 16 {
			t.Fatalf("file exceeded limit: %v, %v", info, err)
		}
	})
	t.Cleanup(func() { _ = db.Close() })
	if err := repository.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	group := types.NewJID("123", types.GroupServer)
	if err := repository.NewGroups(db).Add(ctx, group.String()); err != nil {
		t.Fatal(err)
	}
	account := types.NewJID("101", types.DefaultUserServer)
	messagesRepo := repository.NewMessages(db)
	data := []byte("\x89PNG\r\n\x1a\nsynthetic image content")
	downloads := 0
	receiver := messageReceiver{store: messagesRepo, wa: &whatsmeow.Client{Store: &store.Device{ID: &account}}, ctx: ctx,
		downloadPhoto: func(_ context.Context, _ *waE2E.ImageMessage, file whatsmeow.File) error {
			downloads++
			_, err := file.Write(data)
			return err
		}}
	source := types.MessageSource{Chat: group, Sender: types.NewJID("102", types.HiddenUserServer), IsGroup: true}
	report := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "report", PushName: "Nama A", Timestamp: time.Unix(1000, 0)},
		Message: &waE2E.Message{Conversation: proto.String("LAPORAN CEPAT KONDISI WILAYAH")}}
	if !receiver.handle(report) {
		t.Fatal("report failed")
	}
	photo := &events.Message{Info: types.MessageInfo{MessageSource: source, ID: "photo", Timestamp: time.Unix(1010, 0)},
		Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{FileLength: proto.Uint64(uint64(len(data))), Mimetype: proto.String("image/png")}}}
	if !receiver.handle(photo) || !receiver.handle(photo) || downloads != 1 {
		t.Fatalf("duplicate photo downloaded again: %d", downloads)
	}
	photos, _, _, err := messagesRepo.ListPhotos(ctx, 0, 10)
	messages, _, _, msgErr := messagesRepo.List(ctx, 0, 10)
	if err != nil || msgErr != nil || len(photos) != 1 || len(messages) != 1 || photos[0].SourceID == nil ||
		*photos[0].SourceID != messages[0].ID || messages[0].SenderName != "Nama A" {
		t.Fatalf("unexpected result: photos=%v messages=%v errors=%v,%v", photos, messages, err, msgErr)
	}
	photo.Info.Chat = types.NewJID("456", types.GroupServer)
	photo.Info.ID = "other"
	if !receiver.handle(photo) || downloads != 1 {
		t.Fatal("photo from unselected group was downloaded")
	}
}
