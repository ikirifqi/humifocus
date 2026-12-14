CREATE TABLE checklists (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  day TEXT NOT NULL, name TEXT NOT NULL, created_at INTEGER NOT NULL) STRICT;
CREATE INDEX checklists_by_day ON checklists(user_id, day);
CREATE TABLE checklist_items (
  id TEXT PRIMARY KEY,
  checklist_id TEXT NOT NULL REFERENCES checklists(id) ON DELETE CASCADE,
  text TEXT NOT NULL, done INTEGER NOT NULL, noted INTEGER NOT NULL,
  created_at INTEGER NOT NULL) STRICT;
CREATE INDEX checklist_items_by_checklist ON checklist_items(checklist_id);
