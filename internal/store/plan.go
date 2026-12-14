package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Plan is a user's checklists for one day, in the order they were made.
type Plan struct {
	// Day is the plan's date, YYYY-MM-DD in the user's zone.
	Day        string      `json:"day"`
	Checklists []Checklist `json:"checklists"`
}

// Checklist is a named list of items in a day's plan.
type Checklist struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Items []ChecklistItem `json:"items"`
}

// ChecklistItem is one line of a checklist. Noted records that ticking it
// already made a note, so it never makes a second one; the note itself is
// not linked to the item.
type ChecklistItem struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
	Noted bool   `json:"-"`
}

// PlanDay is the plan date of the day containing now in loc.
func PlanDay(now int64, loc *time.Location) string {
	return time.UnixMilli(now).In(loc).Format(time.DateOnly)
}

// PlanOf returns a user's checklists for day with their items, oldest first.
func (s *Store) PlanOf(ctx context.Context, userID, day string) (*Plan, error) {
	plan := &Plan{Day: day, Checklists: []Checklist{}}
	lists, err := queryAll(ctx, s.q, func(row interface{ Scan(...any) error }) (Checklist, error) {
		c := Checklist{Items: []ChecklistItem{}}
		if err := row.Scan(&c.ID, &c.Name); err != nil {
			return c, fmt.Errorf("store: scan checklist: %w", err)
		}
		return c, nil
	}, "SELECT id, name FROM checklists WHERE user_id = ? AND day = ? ORDER BY created_at, rowid", userID, day)
	if err != nil {
		return nil, err
	}
	index := make(map[string]int, len(lists))
	for i, c := range lists {
		index[c.ID] = i
	}
	type row struct {
		list string
		item ChecklistItem
	}
	items, err := queryAll(ctx, s.q, func(r interface{ Scan(...any) error }) (row, error) {
		var it row
		if err := r.Scan(&it.list, &it.item.ID, &it.item.Text, &it.item.Done, &it.item.Noted); err != nil {
			return it, fmt.Errorf("store: scan checklist item: %w", err)
		}
		return it, nil
	}, `SELECT i.checklist_id, i.id, i.text, i.done, i.noted FROM checklist_items i
		 JOIN checklists c ON c.id = i.checklist_id
		 WHERE c.user_id = ? AND c.day = ? ORDER BY i.created_at, i.rowid`, userID, day)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		c := &lists[index[it.list]]
		c.Items = append(c.Items, it.item)
	}
	if lists != nil {
		plan.Checklists = lists
	}
	return plan, nil
}

// CreateChecklist adds an empty checklist named name to a user's plan for day.
func (s *Store) CreateChecklist(ctx context.Context, userID, day, name string, now int64) (string, error) {
	id := newID()
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO checklists (id, user_id, day, name, created_at) VALUES (?, ?, ?, ?, ?)",
		id, userID, day, name, now)
	if err != nil {
		return "", fmt.Errorf("store: create checklist: %w", err)
	}
	return id, nil
}

// RenameChecklist renames a user's checklist; another user's or a missing
// one answers ErrNotFound.
func (s *Store) RenameChecklist(ctx context.Context, userID, id, name string) error {
	return affectedOne(s.q.ExecContext(ctx,
		"UPDATE checklists SET name = ? WHERE id = ? AND user_id = ?", name, id, userID))
}

// DeleteChecklist deletes a user's checklist and its items. Notes its items
// made stay. Another user's or a missing checklist answers ErrNotFound.
func (s *Store) DeleteChecklist(ctx context.Context, userID, id string) error {
	return affectedOne(s.q.ExecContext(ctx,
		"DELETE FROM checklists WHERE id = ? AND user_id = ?", id, userID))
}

// AddChecklistItem appends an unticked item to a user's checklist; another
// user's or a missing checklist answers ErrNotFound.
func (s *Store) AddChecklistItem(ctx context.Context, userID, checklistID, text string, now int64) (string, error) {
	id := newID()
	res, err := s.q.ExecContext(ctx,
		`INSERT INTO checklist_items (id, checklist_id, text, done, noted, created_at)
		 SELECT ?, id, ?, 0, 0, ? FROM checklists WHERE id = ? AND user_id = ?`,
		id, text, now, checklistID, userID)
	if err := affectedOne(res, err); err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", err
		}
		return "", fmt.Errorf("store: add checklist item: %w", err)
	}
	return id, nil
}

// ChecklistItem returns one of a user's checklist items, or ErrNotFound.
func (s *Store) ChecklistItem(ctx context.Context, userID, id string) (*ChecklistItem, error) {
	var it ChecklistItem
	err := s.q.QueryRowContext(ctx,
		`SELECT i.id, i.text, i.done, i.noted FROM checklist_items i
		 JOIN checklists c ON c.id = i.checklist_id WHERE i.id = ? AND c.user_id = ?`,
		id, userID).Scan(&it.ID, &it.Text, &it.Done, &it.Noted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: read checklist item: %w", err)
	}
	return &it, nil
}

// UpdateChecklistItem writes an item's text and ticks; noted only ever turns
// on. Another user's or a missing item answers ErrNotFound.
func (s *Store) UpdateChecklistItem(ctx context.Context, userID string, it *ChecklistItem) error {
	return affectedOne(s.q.ExecContext(ctx,
		`UPDATE checklist_items SET text = ?, done = ?, noted = noted OR ?
		 WHERE id = ? AND checklist_id IN (SELECT id FROM checklists WHERE user_id = ?)`,
		it.Text, it.Done, it.Noted, it.ID, userID))
}

// DeleteChecklistItem removes one of a user's items. A note it made stays.
func (s *Store) DeleteChecklistItem(ctx context.Context, userID, id string) error {
	return affectedOne(s.q.ExecContext(ctx,
		`DELETE FROM checklist_items
		 WHERE id = ? AND checklist_id IN (SELECT id FROM checklists WHERE user_id = ?)`,
		id, userID))
}
