// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"
)

// Kind is the main content type of a clipboard item.
type Kind string

const (
	KindText  Kind = "text"
	KindImage Kind = "image"
	KindFiles Kind = "files"
)

// SubKind refines a text item.
type SubKind string

const (
	SubRTF   SubKind = "rtf"
	SubHTML  SubKind = "html"
	SubURL   SubKind = "url"
	SubEmail SubKind = "email"
	SubColor SubKind = "color"
	SubPath  SubKind = "path"
)

// ImageFiles lists the image file names clipboard rows reference.
func (d *DB) ImageFiles(ctx context.Context) (map[string]struct{}, error) {
	files, err := d.queryStringSet(ctx,
		"SELECT content FROM clipboard_items WHERE kind = ?", string(KindImage))
	if err != nil {
		return nil, fmt.Errorf("list image files: %w", err)
	}
	return files, nil
}

// Item is one clipboard history row.
type Item struct {
	ID            string    `json:"id"`
	Kind          Kind      `json:"kind"`
	SubKind       *SubKind  `json:"subKind,omitempty"`
	GroupID       *string   `json:"groupId,omitempty"`
	SourceAppID   *string   `json:"sourceAppId,omitempty"`
	Content       string    `json:"content"`
	ContentHash   string    `json:"contentHash"`
	SearchText    *string   `json:"searchText,omitempty"`
	Summary       *string   `json:"summary,omitempty"`
	FileTypes     *string   `json:"fileTypes,omitempty"`
	Size          *int64    `json:"size,omitempty"`
	Width         *int64    `json:"width,omitempty"`
	Height        *int64    `json:"height,omitempty"`
	UseCount      int64     `json:"useCount"`
	IsFavorite    bool      `json:"isFavorite"`
	IsPinned      bool      `json:"isPinned"`
	IsSensitive   bool      `json:"isSensitive"`
	Note          *string   `json:"note,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	SourceAppName *string   `json:"sourceAppName,omitempty"`
	SourceAppIcon *string   `json:"sourceAppIconFile,omitempty"`
}

const insertItemSQL = `INSERT INTO clipboard_items
	(id, kind, sub_kind, group_id, source_app_id, content, content_hash, search_text,
	 summary, file_types, size, width, height, use_count, is_favorite, is_pinned,
	 is_sensitive, note, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Sort selects the history order. Pinned items always come first.
type Sort string

const (
	SortCreatedAt Sort = "createdAtDesc"
	SortUpdatedAt Sort = "updatedAtDesc"
	SortUseCount  Sort = "useCountDesc"
)

// Query filters one page of history.
type Query struct {
	Kind     *Kind
	GroupID  *string
	Filter   string
	Favorite *bool
	Pinned   *bool
	Keyword  string
	Sort     Sort
	Limit    int
	Offset   int
}

// Page is one history page with the total matching the same filters.
type Page struct {
	Items   []Item `json:"items"`
	Total   int64  `json:"total"`
	HasMore bool   `json:"hasMore"`
}

// Hash returns the dedupe key, blake3("<kind>:<content>").
func Hash(kind Kind, content string) string { return HashParts(kind, content) }

// HashParts streams large rich-text components without joining them in memory.
func HashParts(kind Kind, parts ...string) string {
	hasher := blake3.New()
	_, _ = hasher.WriteString(string(kind))
	_, _ = hasher.WriteString(":")
	for _, part := range parts {
		_, _ = hasher.WriteString(part)
	}
	var digest [32]byte
	hasher.Sum(digest[:0])
	var encoded [64]byte
	hex.Encode(encoded[:], digest[:])
	return string(encoded[:])
}

// NewID returns a UUID v4 string.
func NewID() string {
	return uuid.NewString()
}

// Upsert inserts item, or when its content hash already exists bumps the
// existing row's use count and updated_at. The bool reports a dedupe hit.
func (d *DB) Upsert(ctx context.Context, item *Item) (id string, deduplicated bool, err error) {
	if item.ContentHash == "" {
		item.ContentHash = Hash(item.Kind, item.Content)
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if item.SourceAppID != nil && item.SourceAppName != nil {
		if err := ensureApp(ctx, tx, *item.SourceAppID, *item.SourceAppName, item.SourceAppIcon); err != nil {
			return "", false, err
		}
	}
	// Take a write lock before testing for duplicates. A repeated copy never
	// binds the full body or rewrites its FTS index.
	err = tx.QueryRowContext(ctx, `UPDATE clipboard_items
  SET use_count=use_count+1, updated_at=?, source_app_id=?, is_sensitive=MAX(is_sensitive,?)
  WHERE content_hash=? RETURNING id`, now(), item.SourceAppID, item.IsSensitive, item.ContentHash).Scan(&id)
	if err == nil {
		if err := tx.Commit(); err != nil {
			return "", false, err
		}
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("reuse clipboard item: %w", err)
	}
	if item.ID == "" {
		item.ID = NewID()
	}
	if item.UseCount == 0 {
		item.UseCount = 1
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	if _, err := tx.ExecContext(ctx, insertItemSQL, itemArgs(item)...); err != nil {
		return "", false, fmt.Errorf("insert clipboard item: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return item.ID, false, nil
}

const itemColumns = `id, kind, sub_kind, group_id, source_app_id, content, content_hash,
	search_text, summary, file_types, size, width, height, use_count, is_favorite,
	is_pinned, is_sensitive, note, created_at, updated_at`

func itemArgs(item *Item) []any {
	return []any{
		item.ID, item.Kind, item.SubKind, item.GroupID, item.SourceAppID, item.Content,
		item.ContentHash, item.SearchText, item.Summary, item.FileTypes, item.Size,
		item.Width, item.Height, item.UseCount, item.IsFavorite, item.IsPinned,
		item.IsSensitive, item.Note, formatTime(item.CreatedAt), formatTime(item.UpdatedAt),
	}
}

const listColumns = `clipboard_items.id, clipboard_items.kind, clipboard_items.sub_kind,
	clipboard_items.group_id, clipboard_items.source_app_id,
	CASE WHEN clipboard_items.kind = 'image' THEN clipboard_items.content ELSE '' END,
	clipboard_items.content_hash,
	NULL,
	clipboard_items.summary, clipboard_items.file_types, clipboard_items.size,
	clipboard_items.width, clipboard_items.height, clipboard_items.use_count,
	clipboard_items.is_favorite, clipboard_items.is_pinned, clipboard_items.is_sensitive,
	clipboard_items.note, clipboard_items.created_at,
	clipboard_items.updated_at`

// FindByID returns the complete row, including content and search text.
func (d *DB) FindByID(ctx context.Context, id string) (*Item, error) {
	row := d.sql.QueryRowContext(ctx, "SELECT "+itemColumns+" FROM clipboard_items WHERE id = ?", id)
	item, err := scanItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find clipboard item: %w", err)
	}
	return item, nil
}

// Page omits text, full file lists and search bodies. Only the image name
// needs to be fetched alongside summaries. FindByID loads the full value.
func (d *DB) Page(ctx context.Context, q Query) (Page, error) {
	tx, err := d.search.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()
	where, args := filterSQL(q)
	q.Offset = max(q.Offset, 0)
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}

	order := "clipboard_items.is_pinned DESC, "
	switch q.Sort {
	case SortCreatedAt:
		order += "clipboard_items.created_at DESC"
	case SortUseCount:
		order += "clipboard_items.use_count DESC, clipboard_items.created_at DESC"
	default:
		order += "clipboard_items.updated_at DESC, clipboard_items.created_at DESC"
	}
	query := "SELECT " + listColumns + " FROM clipboard_items" + where +
		" ORDER BY " + order + ", clipboard_items.rowid DESC LIMIT ? OFFSET ?"
	rows, err := tx.QueryContext(ctx, query, append(args, limit, q.Offset)...)
	if err != nil {
		return Page{}, fmt.Errorf("query clipboard items: %w", err)
	}
	defer rows.Close()

	var page Page
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return Page{}, fmt.Errorf("scan clipboard item: %w", err)
		}
		page.Items = append(page.Items, *item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("read clipboard items: %w", err)
	}

	if err := loadApps(ctx, tx, page.Items); err != nil {
		return Page{}, fmt.Errorf("load source apps: %w", err)
	}
	// The last non-empty page (including an empty first page) gives an
	// exact count without a second FTS or short-keyword scan.
	end := int64(q.Offset) + int64(len(page.Items))
	if len(page.Items) < limit && (q.Offset == 0 || len(page.Items) > 0) {
		page.Total = end
	} else {
		countQuery := "SELECT COUNT(*) FROM clipboard_items" + where
		if err := tx.QueryRowContext(ctx, countQuery, args...).Scan(&page.Total); err != nil {
			return Page{}, fmt.Errorf("count clipboard items: %w", err)
		}
	}
	page.HasMore = end < page.Total
	return page, nil
}

func filterSQL(q Query) (string, []any) {
	var clauses []string
	var args []any
	keyword := strings.TrimSpace(q.Keyword)

	switch q.Filter {
	case "text", "image", "files":
		clauses = append(clauses, "clipboard_items.kind = ?")
		args = append(args, q.Filter)
	case "url", "email", "color", "path":
		clauses = append(clauses, "clipboard_items.kind = ? AND clipboard_items.sub_kind = ?")
		args = append(args, string(KindText), q.Filter)
	}
	if q.Kind != nil {
		clauses = append(clauses, "clipboard_items.kind = ?")
		args = append(args, *q.Kind)
	}
	if q.GroupID != nil {
		clauses = append(clauses, "clipboard_items.group_id = ?")
		args = append(args, *q.GroupID)
	}
	if q.Favorite != nil {
		clauses = append(clauses, "clipboard_items.is_favorite = ?")
		args = append(args, *q.Favorite)
	}
	if q.Pinned != nil {
		clauses = append(clauses, "clipboard_items.is_pinned = ?")
		args = append(args, *q.Pinned)
	}
	if keyword != "" {
		if expr, ok := ftsExpr(keyword); ok {
			clauses = append(clauses, "clipboard_items.rowid IN (SELECT rowid FROM clipboard_items_fts WHERE clipboard_items_fts MATCH ?)")
			args = append(args, expr)
		} else {
			escaped := escapeLike(keyword)
			clauses = append(clauses, `(clipboard_items.search_text LIKE ? ESCAPE '\' OR clipboard_items.note LIKE ? ESCAPE '\')`)
			args = append(args, "%"+escaped+"%", "%"+escaped+"%")
		}
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// ftsExpr builds a quoted prefix expression when every whitespace token
// is at least three characters, the trigram index's minimum.
func ftsExpr(keyword string) (string, bool) {
	tokens := strings.Fields(keyword)
	if len(tokens) == 0 {
		return "", false
	}
	for _, token := range tokens {
		if utf8.RuneCountInString(token) < 3 {
			return "", false
		}
	}
	quoted := make([]string, 0, len(tokens))
	for _, token := range tokens {
		quoted = append(quoted, `"`+strings.ReplaceAll(token, `"`, `""`)+`"*`)
	}
	return strings.Join(quoted, " "), true
}

func escapeLike(keyword string) string {
	var b strings.Builder
	for _, r := range keyword {
		if r == '\\' || r == '%' || r == '_' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ToggleFavorite flips the favorite flag without touching updated_at.
func (d *DB) ToggleFavorite(ctx context.Context, id string) (bool, error) {
	var value bool
	err := d.sql.QueryRowContext(ctx,
		"UPDATE clipboard_items SET is_favorite = NOT is_favorite WHERE id = ? RETURNING is_favorite", id).Scan(&value)
	if err != nil {
		return false, fmt.Errorf("toggle item favorite: %w", err)
	}
	return value, nil
}

// TogglePinned flips the pinned flag without touching updated_at.
func (d *DB) TogglePinned(ctx context.Context, id string) (bool, error) {
	var value bool
	err := d.sql.QueryRowContext(ctx,
		"UPDATE clipboard_items SET is_pinned = NOT is_pinned WHERE id = ? RETURNING is_pinned", id).Scan(&value)
	if err != nil {
		return false, fmt.Errorf("toggle item pinned: %w", err)
	}
	return value, nil
}

// SetNote replaces an item's note without touching updated_at.
func (d *DB) SetNote(ctx context.Context, id string, note *string) error {
	_, err := d.sql.ExecContext(ctx, "UPDATE clipboard_items SET note = ? WHERE id = ?", note, id)
	if err != nil {
		return fmt.Errorf("update item note: %w", err)
	}
	return nil
}

// MarkFavorite sets the favorite flag without touching updated_at.
func (d *DB) MarkFavorite(ctx context.Context, id string) error {
	if _, err := d.sql.ExecContext(ctx,
		"UPDATE clipboard_items SET is_favorite = 1 WHERE id = ?", id); err != nil {
		return fmt.Errorf("mark item favorite: %w", err)
	}
	return nil
}

// SetGroup moves an item into a group without touching updated_at.
func (d *DB) SetGroup(ctx context.Context, id string, groupID *string) error {
	_, err := d.sql.ExecContext(ctx, "UPDATE clipboard_items SET group_id = ? WHERE id = ?", groupID, id)
	if err != nil {
		return fmt.Errorf("update item group: %w", err)
	}
	return nil
}

// Delete removes one item.
func (d *DB) Delete(ctx context.Context, id string) error {
	_, err := d.DeleteReturningImage(ctx, id)
	return err
}

// ErrProtected is returned when the user must remove a pin or favorite first.
var ErrProtected = errors.New("item is pinned or marked as favorite")

// DeleteReturningImage avoids copying multi-megabyte text into Go just to
// delete it. Only image resources are owned by the store.
func (d *DB) DeleteReturningImage(ctx context.Context, id string) (string, error) {
	var name string
	err := d.sql.QueryRowContext(ctx, `DELETE FROM clipboard_items WHERE id=? AND is_favorite=0 AND is_pinned=0
  RETURNING CASE WHEN kind='image' THEN content ELSE '' END`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		// Check after the guarded DELETE, never before. An old confirmation
		// dialog must not remove a record that has since become protected.
		var exists bool
		err = d.sql.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM clipboard_items WHERE id=?)", id).Scan(&exists)
		if err == nil && exists {
			return "", ErrProtected
		}
	}
	return name, err
}

func (d *DB) ImageReferenced(ctx context.Context, name string) (bool, error) {
	var used bool
	err := d.sql.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM clipboard_items WHERE kind='image' AND content=?)`, name).Scan(&used)
	return used, err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanItem(row scanner) (*Item, error) {
	var item Item
	var createdAt, updatedAt string
	if err := row.Scan(
		&item.ID, &item.Kind, &item.SubKind, &item.GroupID, &item.SourceAppID, &item.Content,
		&item.ContentHash, &item.SearchText, &item.Summary, &item.FileTypes, &item.Size, &item.Width,
		&item.Height, &item.UseCount, &item.IsFavorite, &item.IsPinned, &item.IsSensitive,
		&item.Note, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	item.CreatedAt = parseTime(createdAt)
	item.UpdatedAt = parseTime(updatedAt)
	return &item, nil
}
