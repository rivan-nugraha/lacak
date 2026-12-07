package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"lacak/internal/repository"
)

var (
	reportTitle       = regexp.MustCompile(`(?i)\blaporan\s+cepat\s+kondisi\s+wilayah\b`)
	reportFields      = regexp.MustCompile(`(?im)(?:^|\n)[\s\p{P}\p{S}]*(hari\s*/\s*tanggal|pukul|kecamatan|kelurahan|status\s+kondisi|jenis\s+kejadian|lokasi\s*/\s*alamat\s+spesifik|waktu\s+kejadian|dampak\s+kerusakan|upaya\s+pen(?:anganan|enganan))\s*:`)
	errReportTooLarge = errors.New("report exceeds text limit")
)

type messageStore interface {
	Save(context.Context, repository.IncomingMessage) error
	IsSelected(context.Context, string) (bool, error)
}

type messageReceiver struct {
	store messageStore
	wa    *whatsmeow.Client
	ctx   context.Context
}

func isReport(text string) bool {
	if reportTitle.MatchString(text) {
		return true
	}
	fields := make(map[string]bool)
	for _, match := range reportFields.FindAllStringSubmatch(text, -1) {
		fields[strings.ToLower(match[1])] = true
	}
	return len(fields) >= 3
}

func (r *messageReceiver) message(evt *events.Message) error {
	if evt == nil || !evt.Info.IsGroup || evt.Info.Chat.Server != types.GroupServer || evt.Message == nil {
		return nil
	}
	if evt.IsEdit || evt.IsViewOnce || evt.IsViewOnceV2 || evt.IsViewOnceV2Extension {
		return nil
	}
	selected, err := r.store.IsSelected(r.ctx, evt.Info.Chat.String())
	if err != nil {
		return err
	}
	if !selected {
		return nil
	}
	message := evt.Message
	text := message.GetConversation()
	if text == "" {
		text = message.GetExtendedTextMessage().GetText()
	}
	if text == "" {
		text = message.GetImageMessage().GetCaption()
	}
	if text == "" {
		text = message.GetVideoMessage().GetCaption()
	}
	if !isReport(text) {
		return nil
	}
	if utf8.RuneCountInString(text) > 20000 {
		return errReportTooLarge
	}
	account := r.wa.Store.GetJID().ToNonAD()
	sender := evt.Info.Sender.ToNonAD()
	if account.IsEmpty() || sender.IsEmpty() || evt.Info.ID == "" || evt.Info.Timestamp.IsZero() {
		return fmt.Errorf("report message metadata incomplete")
	}
	return r.store.Save(r.ctx, repository.IncomingMessage{
		AccountID: account.String(),
		GroupID:   evt.Info.Chat.String(),
		MessageID: evt.Info.ID,
		Sender:    sender.String(),
		Timestamp: evt.Info.Timestamp,
		Text:      text,
	})
}

func (r *messageReceiver) handle(event any) bool {
	switch e := event.(type) {
	case *events.Message:
		if err := r.message(e); err != nil {
			if errors.Is(err, errReportTooLarge) {
				log.Print("WhatsApp report rejected: text exceeds limit")
				return true
			}
			log.Print("failed to process WhatsApp report message")
			return false
		}
	case *events.HistorySync:
		for _, conversation := range e.Data.GetConversations() {
			jid, err := types.ParseJID(conversation.GetID())
			if err != nil || jid.Server != types.GroupServer {
				continue
			}
			selected, err := r.store.IsSelected(r.ctx, jid.String())
			if err != nil {
				log.Print("failed to check selected group for WhatsApp history")
				continue
			}
			if !selected {
				continue
			}
			for _, item := range conversation.GetMessages() {
				webMessage := item.GetMessage()
				if webMessage == nil || webMessage.GetMessage().GetProtocolMessage().GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT {
					continue
				}
				msg, err := r.wa.ParseWebMessage(jid, webMessage)
				if err != nil {
					log.Print("failed to parse WhatsApp history message")
					continue
				}
				if err := r.message(msg); err != nil {
					if errors.Is(err, errReportTooLarge) {
						log.Print("WhatsApp history report rejected: text exceeds limit")
					} else {
						log.Print("failed to process WhatsApp history message")
					}
				}
			}
		}
	}
	return true
}
