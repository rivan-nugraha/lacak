package repository

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMigrationsAndConstraints(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "private", "lacak.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}

	_, err = db.ExecContext(ctx, `INSERT INTO reports
		(report_id, source_message_id, timezone, lifecycle, created_at, updated_at)
		VALUES ('r1', 'missing', 'Asia/Jakarta', 'DRAFT', 'now', 'now')`)
	if err == nil {
		t.Fatal("expected foreign key violation")
	}
	_, err = db.ExecContext(ctx, `INSERT INTO source_messages
		(id, account_id, chat_jid, message_id, sender_identity, timestamp_utc, text_original, received_at)
		VALUES ('s1', 'a', 'g', 'm', 'sender', 'now', 'text', 'now')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO source_messages
		(id, account_id, chat_jid, message_id, sender_identity, timestamp_utc, text_original, received_at)
		VALUES ('s2', 'a', 'g', 'm', 'sender', 'now', 'text', 'now')`)
	if err == nil {
		t.Fatal("expected duplicate source message to fail")
	}
}

func TestMigrationChecksumMismatch(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "lacak.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE schema_migrations SET checksum = 'changed'"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err == nil {
		t.Fatal("expected modified migration checksum to fail")
	}
}
