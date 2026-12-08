package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestPhotoMatchingAndGroupScope(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}

	testPhotoLimitPerReport := func(t *testing.T) {
		ctx := context.Background()
		db, err := Open(ctx, filepath.Join(t.TempDir(), "app.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := NewGroups(db).Add(ctx, "1@g.us"); err != nil {
			t.Fatal(err)
		}
		msgs := NewMessages(db)
		at := time.Unix(1000, 0)
		if err := msgs.Save(ctx, IncomingMessage{AccountID: "a", GroupID: "1@g.us", MessageID: "report", Sender: "sender", Timestamp: at, Text: "report"}); err != nil {
			t.Fatal(err)
		}
		p := IncomingPhoto{AccountID: "a", GroupID: "1@g.us", Sender: "sender", ReplyID: "report", Timestamp: at, MIME: "image/png", SHA256: "hash", Content: []byte("x")}
		for i := 0; i < 10; i++ {
			p.MessageID = fmt.Sprintf("photo%d", i)
			if err := msgs.SavePhoto(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if err := msgs.SavePhoto(ctx, p); err != nil {
			t.Fatalf("duplicate must remain idempotent: %v", err)
		}
		p.MessageID = "photo11"
		if err := msgs.SavePhoto(ctx, p); !errors.Is(err, ErrPhotoLimit) {
			t.Fatalf("expected photo limit, got %v", err)
		}
	}
	t.Run("photo limit per report", testPhotoLimitPerReport)
	t.Cleanup(func() { _ = db.Close() })
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	groups := NewGroups(db)
	msgs := NewMessages(db)
	if err := groups.Add(ctx, "one@g.us"); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	report := IncomingMessage{AccountID: "account", GroupID: "one@g.us", MessageID: "a1", Sender: "a", SenderName: "A", Timestamp: at, Text: "report A"}
	if err := msgs.Save(ctx, report); err != nil {
		t.Fatal(err)
	}
	report.MessageID, report.Sender, report.Text = "b1", "b", "report B"
	if err := msgs.Save(ctx, report); err != nil {
		t.Fatal(err)
	}
	photo := IncomingPhoto{AccountID: "account", GroupID: "one@g.us", MessageID: "photo1", Sender: "a", Timestamp: at.Add(time.Minute), MIME: "image/png", SHA256: "hash", Content: []byte("photo")}
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	report.MessageID, report.Sender = "a2", "a"
	if err := msgs.Save(ctx, report); err != nil {
		t.Fatal(err)
	}
	photo.MessageID = "ambiguous"
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	photo.MessageID, photo.ReplyID = "reply", "a1"
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	photo.MessageID, photo.ReplyID, photo.Timestamp = "outside", "", at.Add(11*time.Minute)
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	photos, _, _, err := msgs.ListPhotos(ctx, 0, 10)
	if err != nil || len(photos) != 3 || photos[0].SourceID == nil || photos[1].SourceID != nil ||
		photos[2].SourceID == nil || *photos[0].SourceID != *photos[2].SourceID {
		t.Fatalf("unexpected matches: %+v, %v", photos, err)
	}
	messages, _, _, err := msgs.List(ctx, 0, 10)
	if err != nil || messages[0].SenderName != "A" || messages[0].ID != *photos[0].SourceID {
		t.Fatalf("unexpected sender/report: %+v, %v", messages, err)
	}
	if err := groups.Remove(ctx, "one@g.us"); err != nil {
		t.Fatal(err)
	}
	photosAfter, _, _, err := msgs.ListPhotos(ctx, 0, 10)
	if err != nil || len(photosAfter) != 0 {
		t.Fatalf("removed group visible: %+v, %v", photosAfter, err)
	}
	if _, _, err := msgs.PhotoContent(ctx, photos[0].ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed group's photo content must be inaccessible: %v", err)
	}
	photo.MessageID = "after-removal"
	photo.ReplyID = "a1"
	if err := msgs.SavePhoto(ctx, photo); err != nil {
		t.Fatal(err)
	}
	if err := groups.Add(ctx, "one@g.us"); err != nil {
		t.Fatal(err)
	}
	restored, _, _, err := msgs.ListPhotos(ctx, 0, 10)
	if err != nil || len(restored) != 3 {
		t.Fatalf("photo saved after removal: %+v, %v", restored, err)
	}
}
