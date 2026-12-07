package repository

import (
	"context"
	"database/sql"
	"fmt"
)

type Groups struct {
	db *sql.DB
}

func NewGroups(db *sql.DB) *Groups {
	return &Groups{db: db}
}

func (g *Groups) List(ctx context.Context) ([]string, error) {
	rows, err := g.db.QueryContext(ctx, "SELECT group_jid FROM allowed_groups ORDER BY group_jid")
	if err != nil {
		return nil, fmt.Errorf("list selected groups: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read selected group: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate selected groups: %w", err)
	}
	return ids, nil
}

func (g *Groups) Add(ctx context.Context, id string) error {
	if _, err := g.db.ExecContext(ctx, "INSERT INTO allowed_groups (group_jid) VALUES (?) ON CONFLICT(group_jid) DO NOTHING", id); err != nil {
		return fmt.Errorf("select group: %w", err)
	}
	return nil
}

func (g *Groups) Remove(ctx context.Context, id string) error {
	if _, err := g.db.ExecContext(ctx, "DELETE FROM allowed_groups WHERE group_jid = ?", id); err != nil {
		return fmt.Errorf("remove selected group: %w", err)
	}
	return nil
}

func (g *Groups) Clear(ctx context.Context) error {
	if _, err := g.db.ExecContext(ctx, "DELETE FROM allowed_groups"); err != nil {
		return fmt.Errorf("clear selected groups: %w", err)
	}
	return nil
}
