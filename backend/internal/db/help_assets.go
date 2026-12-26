package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"research-platform/backend/internal/models"
)

const helpAssetColumns = `id, filename, content_type, size_bytes, uploaded_by, uploaded_by_name, created_at`

func scanHelpAsset(row interface{ Scan(dest ...any) error }) (models.HelpAsset, error) {
	var a models.HelpAsset
	err := row.Scan(&a.ID, &a.Filename, &a.ContentType, &a.SizeBytes,
		&a.UploadedBy, &a.UploadedByName, &a.CreatedAt)
	return a, err
}

func isHelpAssetUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (d *DB) ListHelpAssets(ctx context.Context) ([]models.HelpAsset, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+helpAssetColumns+` FROM help_assets ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.HelpAsset{}
	for rows.Next() {
		a, err := scanHelpAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) GetHelpAssetByFilename(ctx context.Context, filename string) (models.HelpAsset, []byte, error) {
	var a models.HelpAsset
	var data []byte
	err := d.pool.QueryRow(ctx, `SELECT `+helpAssetColumns+`, data FROM help_assets WHERE filename = $1`, filename).
		Scan(&a.ID, &a.Filename, &a.ContentType, &a.SizeBytes, &a.UploadedBy, &a.UploadedByName, &a.CreatedAt, &data)
	return a, data, err
}

func (d *DB) GetHelpAssetByID(ctx context.Context, id int64) (models.HelpAsset, error) {
	return scanHelpAsset(d.pool.QueryRow(ctx, `SELECT `+helpAssetColumns+` FROM help_assets WHERE id = $1`, id))
}

// CreateOrReuseHelpAsset 按 sha256 去重：已存在同内容图片时回填已有元数据并返回 reused=true。
func (d *DB) CreateOrReuseHelpAsset(ctx context.Context, asset *models.HelpAsset, sumHex string, data []byte) (bool, error) {
	existing, err := scanHelpAsset(d.pool.QueryRow(ctx,
		`SELECT `+helpAssetColumns+` FROM help_assets WHERE sha256 = $1`, sumHex))
	if err == nil {
		*asset = existing
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	err = d.pool.QueryRow(ctx,
		`INSERT INTO help_assets (filename, sha256, content_type, size_bytes, data, uploaded_by, uploaded_by_name)
		 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
		asset.Filename, sumHex, asset.ContentType, asset.SizeBytes, data,
		asset.UploadedBy, asset.UploadedByName).Scan(&asset.ID, &asset.CreatedAt)
	if err != nil {
		if isHelpAssetUniqueViolation(err) {
			existing, e2 := scanHelpAsset(d.pool.QueryRow(ctx,
				`SELECT `+helpAssetColumns+` FROM help_assets WHERE sha256 = $1`, sumHex))
			if e2 == nil {
				*asset = existing
				return true, nil
			}
		}
		return false, err
	}
	return false, nil
}

func (d *DB) HelpAssetReferenced(ctx context.Context, filename string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM help_docs WHERE content LIKE '%' || $1 || '%')`, filename).Scan(&exists)
	return exists, err
}

func (d *DB) DeleteHelpAsset(ctx context.Context, id int64) error {
	tag, err := d.pool.Exec(ctx, `DELETE FROM help_assets WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
