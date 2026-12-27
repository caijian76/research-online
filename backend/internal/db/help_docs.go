package db

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5/pgconn"

	"research-platform/backend/internal/models"
)

var ErrHelpSlugTaken = errors.New("help doc slug already taken")

const helpDocColumns = `id, slug, title, group_name, sort, content, published, updated_by, updated_by_name, created_at, updated_at`

func scanHelpDoc(row interface{ Scan(dest ...any) error }) (models.HelpDoc, error) {
	var doc models.HelpDoc
	err := row.Scan(&doc.ID, &doc.Slug, &doc.Title, &doc.GroupName, &doc.Sort,
		&doc.Content, &doc.Published, &doc.UpdatedBy, &doc.UpdatedByName,
		&doc.CreatedAt, &doc.UpdatedAt)
	return doc, err
}

func (d *DB) ListHelpDocs(ctx context.Context, publishedOnly bool) ([]models.HelpDoc, error) {
	query := `SELECT h.id, h.slug, h.title, h.group_name, h.sort, h.content, h.published,
		h.updated_by, h.updated_by_name, h.created_at, h.updated_at
		FROM help_docs h LEFT JOIN help_doc_groups g ON g.name = h.group_name`
	if publishedOnly {
		query += ` WHERE h.published = TRUE`
	}
	query += ` ORDER BY COALESCE(g.sort, 2147483647), h.group_name, h.sort, h.id`
	rows, err := d.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.HelpDoc{}
	for rows.Next() {
		doc, err := scanHelpDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

func (d *DB) GetHelpDocBySlug(ctx context.Context, slug string) (models.HelpDoc, error) {
	return scanHelpDoc(d.pool.QueryRow(ctx, `SELECT `+helpDocColumns+` FROM help_docs WHERE slug = $1`, slug))
}

func (d *DB) GetHelpDocByID(ctx context.Context, id int64) (models.HelpDoc, error) {
	return scanHelpDoc(d.pool.QueryRow(ctx, `SELECT `+helpDocColumns+` FROM help_docs WHERE id = $1`, id))
}

func isHelpSlugConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (d *DB) CreateHelpDoc(ctx context.Context, doc *models.HelpDoc) error {
	err := d.pool.QueryRow(ctx,
		`INSERT INTO help_docs (slug, title, group_name, sort, content, published, updated_by, updated_by_name)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id, created_at, updated_at`,
		doc.Slug, doc.Title, doc.GroupName, doc.Sort, doc.Content, doc.Published,
		doc.UpdatedBy, doc.UpdatedByName).Scan(&doc.ID, &doc.CreatedAt, &doc.UpdatedAt)
	if err != nil {
		if isHelpSlugConflict(err) {
			return ErrHelpSlugTaken
		}
		return err
	}
	return nil
}

func (d *DB) UpdateHelpDoc(ctx context.Context, doc *models.HelpDoc) error {
	tag, err := d.pool.Exec(ctx,
		`UPDATE help_docs SET slug=$1, title=$2, group_name=$3, sort=$4, content=$5,
		 published=$6, updated_by=$7, updated_by_name=$8, updated_at=now() WHERE id=$9`,
		doc.Slug, doc.Title, doc.GroupName, doc.Sort, doc.Content, doc.Published,
		doc.UpdatedBy, doc.UpdatedByName, doc.ID)
	if err != nil {
		if isHelpSlugConflict(err) {
			return ErrHelpSlugTaken
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteHelpDoc(ctx context.Context, id int64) error {
	tag, err := d.pool.Exec(ctx, `DELETE FROM help_docs WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SeedHelpDocs 在帮助文档表为空时写入初始文档，便于部署后开箱即用。
func (d *DB) SeedHelpDocs(ctx context.Context, docs []models.HelpDoc) error {
	var count int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM help_docs`).Scan(&count); err != nil {
		return err
	}
	if count > 0 || len(docs) == 0 {
		return nil
	}
	for _, doc := range docs {
		if _, err := d.pool.Exec(ctx,
			`INSERT INTO help_docs (slug, title, group_name, sort, content, published)
			 VALUES ($1,$2,$3,$4,$5,TRUE) ON CONFLICT (slug) DO NOTHING`,
			doc.Slug, doc.Title, doc.GroupName, doc.Sort, doc.Content); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) ListHelpDocGroups(ctx context.Context) ([]models.HelpDocGroup, error) {
	rows, err := d.pool.Query(ctx, `SELECT id, name, sort FROM help_doc_groups ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.HelpDocGroup{}
	for rows.Next() {
		var g models.HelpDocGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Sort); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SyncHelpDocGroups 表为空时写入默认顺序，之后仅追加尚未登记的现存文档分组，不覆盖已有顺序。
func (d *DB) SyncHelpDocGroups(ctx context.Context, defaults []string) error {
	var count int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM help_doc_groups`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		for i, name := range defaults {
			if _, err := d.pool.Exec(ctx,
				`INSERT INTO help_doc_groups (name, sort) VALUES ($1,$2) ON CONFLICT (name) DO NOTHING`,
				name, (i+1)*10); err != nil {
				return err
			}
		}
	}
	rows, err := d.pool.Query(ctx, `SELECT DISTINCT group_name FROM help_docs`)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	maxSort := 0
	if err := d.pool.QueryRow(ctx, `SELECT COALESCE(MAX(sort), 0) FROM help_doc_groups`).Scan(&maxSort); err != nil {
		return err
	}
	for _, name := range names {
		maxSort += 10
		if _, err := d.pool.Exec(ctx,
			`INSERT INTO help_doc_groups (name, sort) VALUES ($1,$2) ON CONFLICT (name) DO NOTHING`,
			name, maxSort); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceHelpDocGroupsOrder 按给定顺序重排现存文档分组；未列出的分组追加到末尾，避免丢失。
func (d *DB) ReplaceHelpDocGroupsOrder(ctx context.Context, names []string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT DISTINCT group_name FROM help_docs`)
	if err != nil {
		return err
	}
	docGroups := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		docGroups[n] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	ordered := []string{}
	seen := map[string]bool{}
	for _, n := range names {
		if !seen[n] && docGroups[n] {
			ordered = append(ordered, n)
			seen[n] = true
		}
	}
	rest := []string{}
	for n := range docGroups {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	ordered = append(ordered, rest...)
	if _, err := tx.Exec(ctx, `DELETE FROM help_doc_groups`); err != nil {
		return err
	}
	for i, n := range ordered {
		if _, err := tx.Exec(ctx, `INSERT INTO help_doc_groups (name, sort) VALUES ($1,$2)`, n, (i+1)*10); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
