package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Message struct {
	ID         string `json:"id"`
	GroupID    string `json:"group_id"`
	MessageID  string `json:"message_id"`
	Timestamp  string `json:"timestamp"`
	Text       string `json:"text"`
	SenderName string `json:"sender_name"`
	cursor     int64
}

type IncomingMessage struct {
	AccountID  string
	GroupID    string
	MessageID  string
	Sender     string
	SenderName string
	Timestamp  time.Time
	Text       string
}

type Messages struct {
	db *sql.DB
}

func NewMessages(db *sql.DB) *Messages {
	return &Messages{db: db}
}

func (m *Messages) IsSelected(ctx context.Context, groupID string) (bool, error) {
	var selected bool
	err := m.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM allowed_groups WHERE group_jid = ?)`, groupID).Scan(&selected)
	if err != nil {
		return false, fmt.Errorf("check selected group: %w", err)
	}
	return selected, nil
}

func (m *Messages) Save(ctx context.Context, msg IncomingMessage) error {
	_, err := m.db.ExecContext(ctx, `INSERT INTO source_messages
		(id, account_id, chat_jid, message_id, sender_identity, timestamp_utc, text_original, received_at, sender_name)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM allowed_groups WHERE group_jid = ?)
		ON CONFLICT(account_id, chat_jid, message_id) DO NOTHING`,
		uuid.NewString(), msg.AccountID, msg.GroupID, msg.MessageID, msg.Sender,
		msg.Timestamp.UTC().Format(time.RFC3339Nano), msg.Text, time.Now().UTC().Format(time.RFC3339Nano), msg.SenderName, msg.GroupID)
	if err != nil {
		return fmt.Errorf("save source message: %w", err)
	}
	return nil
}

func (m *Messages) List(ctx context.Context, after int64, limit int) ([]Message, int64, bool, error) {
	rows, err := m.db.QueryContext(ctx, `SELECT s.rowid, s.id, s.chat_jid, s.message_id, s.timestamp_utc, s.text_original, s.sender_name
		FROM source_messages s
		WHERE s.rowid > ? AND EXISTS (SELECT 1 FROM allowed_groups g WHERE g.group_jid = s.chat_jid)
		ORDER BY s.rowid LIMIT ?`, after, limit+1)
	if err != nil {
		return nil, after, false, fmt.Errorf("list source messages: %w", err)
	}
	defer rows.Close()
	messages := make([]Message, 0, limit)
	next := after
	hasMore := false
	for rows.Next() {
		var msg Message
		if err := rows.Scan(&msg.cursor, &msg.ID, &msg.GroupID, &msg.MessageID, &msg.Timestamp, &msg.Text, &msg.SenderName); err != nil {
			return nil, after, false, fmt.Errorf("read source message: %w", err)
		}
		if len(messages) == limit {
			hasMore = true
			break
		}
		messages = append(messages, msg)
		next = msg.cursor
	}
	if err := rows.Err(); err != nil {
		return nil, after, false, fmt.Errorf("iterate source messages: %w", err)
	}
	return messages, next, hasMore, nil
}
