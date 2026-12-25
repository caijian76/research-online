package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"research-platform/backend/internal/models"
)

var ErrTagUsed = errors.New("tag already used")

const customImageCols = `c.id,c.name,c.description,c.repository,c.tag,c.status,c.base_image_ref,c.base_image_digest,c.architecture,c.manifest_digest,c.config_digest,c.layer_digest,c.compressed_size,c.uncompressed_size,c.source_snapshot_id,c.source_snapshot_name,c.source_env_id,c.source_env_name,c.source_env_namespace,c.source_env_pod_name,c.source_template_id,c.source_template_name,c.created_by,c.created_by_name,c.created_at,c.started_at,c.finished_at,c.build_job_namespace,c.build_job_name,c.build_pvc_name,c.error,c.retired_at,c.retired_by_name,c.purged_at,c.purged_by_name,(SELECT count(*) FROM templates t WHERE t.custom_image_id=c.id),(SELECT count(*) FROM environments e WHERE e.custom_image_id=c.id)`

const customImageFrom = ` FROM custom_images c`

func scanCustomImage(row pgx.Row) (*models.CustomImage, error) {
	var c models.CustomImage
	err := row.Scan(&c.ID, &c.Name, &c.Description, &c.Repository, &c.Tag, &c.Status, &c.BaseImageRef, &c.BaseImageDigest, &c.Architecture, &c.ManifestDigest, &c.ConfigDigest, &c.LayerDigest, &c.CompressedSize, &c.UncompressedSize, &c.SourceSnapshotID, &c.SourceSnapshotName, &c.SourceEnvID, &c.SourceEnvName, &c.SourceEnvNamespace, &c.SourceEnvPodName, &c.SourceTemplateID, &c.SourceTemplateName, &c.CreatedBy, &c.CreatedByName, &c.CreatedAt, &c.StartedAt, &c.FinishedAt, &c.BuildJobNamespace, &c.BuildJobName, &c.BuildPVCName, &c.Error, &c.RetiredAt, &c.RetiredByName, &c.PurgedAt, &c.PurgedByName, &c.TemplateRefs, &c.EnvRefs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if c.ManifestDigest != "" {
		c.ImageRef = c.Repository + "@" + c.ManifestDigest
	} else {
		c.ImageRef = c.Repository + ":" + c.Tag
	}
	return &c, nil
}

func (d *DB) CreateCustomImage(ctx context.Context, c *models.CustomImage) (*models.CustomImage, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO custom_images
		(name,description,repository,tag,status,base_image_ref,base_image_digest,architecture,source_snapshot_id,source_snapshot_name,source_env_id,source_env_name,source_env_namespace,source_env_pod_name,source_template_id,source_template_name,created_by,created_by_name)
		VALUES ($1,$2,$3,$4,'queued',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		c.Name, c.Description, c.Repository, c.Tag, c.BaseImageRef, c.BaseImageDigest, c.Architecture,
		c.SourceSnapshotID, c.SourceSnapshotName, c.SourceEnvID, c.SourceEnvName, c.SourceEnvNamespace, c.SourceEnvPodName,
		c.SourceTemplateID, c.SourceTemplateName, c.CreatedBy, c.CreatedByName).Scan(&id)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO image_tags (repository,tag,custom_image_id,state) VALUES ($1,$2,$3,'reserved')`,
		c.Repository, c.Tag, id); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrTagUsed
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d.GetCustomImage(ctx, id)
}

func (d *DB) GetCustomImage(ctx context.Context, id int64) (*models.CustomImage, error) {
	return scanCustomImage(d.pool.QueryRow(ctx, `SELECT `+customImageCols+customImageFrom+` WHERE c.id=$1`, id))
}

func (d *DB) ListCustomImages(ctx context.Context, all bool, userID int64, status string) ([]models.CustomImage, error) {
	q := `SELECT ` + customImageCols + customImageFrom + ` WHERE 1=1`
	args := []any{}
	if !all {
		args = append(args, userID)
		q += fmt.Sprintf(" AND c.created_by=$%d", len(args))
	}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND c.status=$%d", len(args))
	} else {
		q += " AND c.status <> 'purged'"
	}
	q += ` ORDER BY c.id DESC`
	rows, err := d.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.CustomImage{}
	for rows.Next() {
		c, err := scanCustomImage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (d *DB) ClaimNextQueuedCustomImage(ctx context.Context) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `SELECT id FROM custom_images WHERE status='queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='preparing',started_at=COALESCE(started_at,now()),updated_at=now() WHERE id=$1`, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return id, nil
}

func (d *DB) ListResumableCustomImages(ctx context.Context) ([]int64, error) {
	rows, err := d.pool.Query(ctx, `SELECT id FROM custom_images WHERE status IN ('preparing','building','verifying') ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (d *DB) UpdateCustomImageBuildInfo(ctx context.Context, id int64, status, jobNS, jobName, pvcName string) error {
	_, err := d.pool.Exec(ctx, `UPDATE custom_images SET status=$2,build_job_namespace=$3,build_job_name=$4,build_pvc_name=$5,updated_at=now() WHERE id=$1`,
		id, status, jobNS, jobName, pvcName)
	return err
}

func (d *DB) UpdateCustomImageStatus(ctx context.Context, id int64, status string) error {
	_, err := d.pool.Exec(ctx, `UPDATE custom_images SET status=$2,updated_at=now() WHERE id=$1`, id, status)
	return err
}

func (d *DB) UpdateCustomImageReady(ctx context.Context, id int64, manifestDigest, configDigest, layerDigest string, compressed, uncompressed int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='ready',manifest_digest=$2,config_digest=$3,layer_digest=$4,compressed_size=$5,uncompressed_size=$6,error='',finished_at=now(),updated_at=now() WHERE id=$1`,
		id, manifestDigest, configDigest, layerDigest, compressed, uncompressed); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE image_tags SET state='published' WHERE custom_image_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) UpdateCustomImageFailed(ctx context.Context, id int64, msg string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='failed',error=$2,finished_at=now(),updated_at=now() WHERE id=$1`, id, msg); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE image_tags SET state='tombstoned' WHERE custom_image_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) RetireCustomImage(ctx context.Context, id, by int64, byName string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='retired',retired_at=now(),retired_by=$2,retired_by_name=$3,updated_at=now() WHERE id=$1`, id, by, byName); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE image_tags SET state='tombstoned' WHERE custom_image_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) RepublishCustomImage(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='ready',retired_at=NULL,retired_by=0,retired_by_name='',updated_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE image_tags SET state='published' WHERE custom_image_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) PurgeCustomImage(ctx context.Context, id, by int64, byName string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET status='purged',purged_at=now(),purged_by=$2,purged_by_name=$3,updated_at=now() WHERE id=$1`, id, by, byName); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE image_tags SET state='tombstoned' WHERE custom_image_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) CountCustomImageTemplateRefs(ctx context.Context, id int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM templates WHERE custom_image_id=$1`, id).Scan(&n)
	return n, err
}

func (d *DB) CountCustomImageEnvRefs(ctx context.Context, id int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM environments WHERE custom_image_id=$1`, id).Scan(&n)
	return n, err
}

func (d *DB) CountActiveBuildsBySnapshot(ctx context.Context, snapshotID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE source_snapshot_id=$1 AND status IN ('queued','preparing','building','verifying')`, snapshotID).Scan(&n)
	return n, err
}

func (d *DB) CountOtherCustomImagesByDigest(ctx context.Context, repository, manifestDigest string, excludeID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE repository=$1 AND manifest_digest=$2 AND id<>$3 AND status<>'purged'`,
		repository, manifestDigest, excludeID).Scan(&n)
	return n, err
}

func (d *DB) CountActiveBuildsByEnv(ctx context.Context, envID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE source_env_id=$1 AND status IN ('queued','preparing','building','verifying')`, envID).Scan(&n)
	return n, err
}

const sourceSnapshotCols = `s.id,s.name,s.description,s.k8s_name,s.status,s.size_bytes,s.created_at,e.id,e.name,e.pod_name,e.pvc_name,e.namespace,e.user_id,COALESCE(usr.username,''),e.template_id,COALESCE(t.name,''),COALESCE(NULLIF(e.image_pinned,''),e.image),e.rootpv,(SELECT count(*) FROM custom_images c WHERE c.source_snapshot_id=s.id AND c.status IN ('queued','preparing','building','verifying'))`

const sourceSnapshotFrom = ` FROM snapshots s JOIN environments e ON e.id=s.env_id LEFT JOIN users usr ON usr.id=e.user_id LEFT JOIN templates t ON t.id=e.template_id`

func scanSourceSnapshot(row pgx.Row) (*models.SourceSnapshot, error) {
	var s models.SourceSnapshot
	err := row.Scan(&s.SnapshotID, &s.SnapshotName, &s.Description, &s.K8sName, &s.Status, &s.SizeBytes, &s.CreatedAt,
		&s.EnvID, &s.EnvName, &s.PodName, &s.PVCName, &s.Namespace, &s.UserID, &s.Username, &s.TemplateID, &s.TemplateName, &s.Image, &s.RootPV, &s.ActiveBuilds)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Buildable = true
	if !s.RootPV {
		s.Buildable = false
		s.BuildBlockReason = "来源环境不是 RootPV 模式"
	} else if s.Image == "" || !strings.Contains(s.Image, "@sha256:") {
		s.Buildable = false
		s.BuildBlockReason = "环境镜像未固定为 digest"
	} else if s.PodName == "" {
		s.Buildable = false
		s.BuildBlockReason = "来源环境缺少 RootPV 路径信息"
	}
	return &s, nil
}

func (d *DB) ListSourceSnapshots(ctx context.Context, all bool, userID int64) ([]models.SourceSnapshot, error) {
	q := `SELECT ` + sourceSnapshotCols + sourceSnapshotFrom + ` WHERE s.status='ready'`
	args := []any{}
	if !all {
		args = append(args, userID)
		q += fmt.Sprintf(" AND e.user_id=$%d", len(args))
	}
	q += ` ORDER BY s.id DESC`
	rows, err := d.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SourceSnapshot{}
	for rows.Next() {
		s, err := scanSourceSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) GetSourceSnapshot(ctx context.Context, snapshotID int64) (*models.SourceSnapshot, error) {
	return scanSourceSnapshot(d.pool.QueryRow(ctx, `SELECT `+sourceSnapshotCols+sourceSnapshotFrom+` WHERE s.id=$1`, snapshotID))
}

func (d *DB) CountActiveCustomImageBuilds(ctx context.Context) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE status IN ('queued','preparing','building','verifying')`).Scan(&n)
	return n, err
}

func (d *DB) UpdateCustomImageNamespaces(ctx context.Context, oldNS, newNS string) error {
	_, err := d.pool.Exec(ctx, `UPDATE custom_images
		SET source_env_namespace=CASE WHEN source_env_namespace=$1 THEN $2 ELSE source_env_namespace END,
		    build_job_namespace=CASE WHEN build_job_namespace=$1 THEN $2 ELSE build_job_namespace END
		WHERE source_env_namespace=$1 OR build_job_namespace=$1`, oldNS, newNS)
	return err
}

func (d *DB) CountCustomImagesByCreator(ctx context.Context, userID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE created_by=$1 AND status<>'purged'`, userID).Scan(&n)
	return n, err
}
