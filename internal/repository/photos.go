package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type IncomingPhoto struct {
	AccountID, GroupID, MessageID, Sender, SenderAlt, ReplyID string
	Timestamp                                                 time.Time
	MIME, SHA256                                              string
	Content                                                   []byte
}

type Photo struct {
	ID        string  `json:"id"`
	SourceID  *string `json:"source_id"`
	GroupID   string  `json:"group_id"`
	MessageID string  `json:"message_id"`
	Timestamp string  `json:"timestamp"`
	MIME      string  `json:"mime_type"`
	SHA256    string  `json:"sha256"`
	cursor    int64
}

var ErrPhotoLimit = errors.New("photo limit reached")

func (m *Messages) HasPhotoCandidate(ctx context.Context, p IncomingPhoto) (bool, error) {
	query := `SELECT EXISTS(SELECT 1 FROM source_messages WHERE account_id=? AND chat_jid=?
		AND (sender_identity=? OR (? != '' AND sender_identity=?))`
	args := []any{p.AccountID, p.GroupID, p.Sender, p.SenderAlt, p.SenderAlt}
	if p.ReplyID != "" {
		query += ` AND message_id=?`
		args = append(args, p.ReplyID)
	} else {
		query += ` AND julianday(timestamp_utc) <= julianday(?) AND julianday(timestamp_utc) >= julianday(?)`
		args = append(args, p.Timestamp.UTC().Format(time.RFC3339Nano), p.Timestamp.Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	}
	var exists bool
	if err := m.db.QueryRowContext(ctx, query+`)`, args...).Scan(&exists); err != nil {
		return false, fmt.Errorf("check photo report candidate: %w", err)
	}
	return exists, nil
}

func (m *Messages) PhotoKnown(ctx context.Context, account, group, id string) (bool, error) {
	var exists bool
	err := m.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM source_photos
		WHERE account_id=? AND chat_jid=? AND message_id=?)`, account, group, id).Scan(&exists)
	return exists, err
}

func (m *Messages) SavePhoto(ctx context.Context, p IncomingPhoto) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin photo transaction: %w", err)
	}
	defer tx.Rollback()

	query := `SELECT id FROM source_messages WHERE account_id=? AND chat_jid=?
		AND (sender_identity=? OR (? != '' AND sender_identity=?))`
	args := []any{p.AccountID, p.GroupID, p.Sender, p.SenderAlt, p.SenderAlt}
	if p.ReplyID != "" {
		query += ` AND message_id=?`
		args = append(args, p.ReplyID)
	} else {
		query += ` AND julianday(timestamp_utc) <= julianday(?) AND julianday(timestamp_utc) >= julianday(?)`
		args = append(args, p.Timestamp.UTC().Format(time.RFC3339Nano), p.Timestamp.Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
	}
	rows, err := tx.QueryContext(ctx, query+" LIMIT 2", args...)
	if err != nil {
		return fmt.Errorf("find photo report: %w", err)
	}
	var matches []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("read photo report: %w", err)
		}
		matches = append(matches, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fmt.Errorf("iterate photo reports: %w", err)
	}
	// No report candidate means the image is not collected as documentation.
	if len(matches) == 0 {
		return tx.Commit()
	}
	var sourceID any
	if len(matches) == 1 {
		sourceID = matches[0]
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM source_photos WHERE source_message_id=?`, sourceID).Scan(&count); err != nil {
			return fmt.Errorf("count report photos: %w", err)
		}
		if count >= 10 {
			var duplicate bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM source_photos WHERE account_id=? AND chat_jid=? AND message_id=?)`, p.AccountID, p.GroupID, p.MessageID).Scan(&duplicate); err != nil {
				return fmt.Errorf("check duplicate photo: %w", err)
			}
			if duplicate {
				return tx.Commit()
			}
			return ErrPhotoLimit
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO source_photos
		(id, account_id, chat_jid, message_id, sender_identity, source_message_id, timestamp_utc, mime_type, sha256, content)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM allowed_groups WHERE group_jid=?)
		ON CONFLICT(account_id, chat_jid, message_id) DO NOTHING`,
		uuid.NewString(), p.AccountID, p.GroupID, p.MessageID, p.Sender, sourceID,
		p.Timestamp.UTC().Format(time.RFC3339Nano), p.MIME, p.SHA256, p.Content, p.GroupID)
	if err != nil {
		return fmt.Errorf("save photo: %w", err)
	}
	return tx.Commit()
}

func (m *Messages) ListPhotos(ctx context.Context, after int64, limit int) ([]Photo, int64, bool, error) {
	rows, err := m.db.QueryContext(ctx, `SELECT p.rowid, p.id, p.source_message_id, p.chat_jid, p.message_id, p.timestamp_utc, p.mime_type, p.sha256
		FROM source_photos p WHERE p.rowid > ?
		AND EXISTS (SELECT 1 FROM allowed_groups g WHERE g.group_jid=p.chat_jid)
		ORDER BY p.rowid LIMIT ?`, after, limit+1)
	if err != nil {
		return nil, after, false, fmt.Errorf("list photos: %w", err)
	}
	defer rows.Close()
	photos := make([]Photo, 0, limit)
	next := after
	for rows.Next() {
		var photo Photo
		if err := rows.Scan(&photo.cursor, &photo.ID, &photo.SourceID, &photo.GroupID, &photo.MessageID, &photo.Timestamp, &photo.MIME, &photo.SHA256); err != nil {
			return nil, after, false, fmt.Errorf("read photo: %w", err)
		}
		if len(photos) == limit {
			return photos, next, true, nil
		}
		photos = append(photos, photo)
		next = photo.cursor
	}
	if err := rows.Err(); err != nil {
		return nil, after, false, fmt.Errorf("iterate photos: %w", err)
	}
	return photos, next, false, nil
}

func (m *Messages) PhotoContent(ctx context.Context, id string) ([]byte, string, error) {
	var content []byte
	var mime string
	err := m.db.QueryRowContext(ctx, `SELECT p.content, p.mime_type FROM source_photos p
		WHERE p.id=? AND EXISTS (SELECT 1 FROM allowed_groups g WHERE g.group_jid=p.chat_jid)`, id).Scan(&content, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", sql.ErrNoRows
	}
	if err != nil {
		return nil, "", fmt.Errorf("read photo content: %w", err)
	}
	return content, mime, nil
}
