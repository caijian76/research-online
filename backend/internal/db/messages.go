package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"research-platform/backend/internal/models"
)

const messageColumns = `id, batch_id, sender_id, sender_name, recipient_id, category, title, content, link, read_at, created_at`
const batchColumns = `id, sender_id, sender_name, category, title, content, link, recipient_count, created_at`
const requestColumns = `r.id, r.user_id, COALESCE(u.username,''), COALESCE(u.display_name,''), r.cpu_milli, r.mem_mi, r.storage_gi, r.gpu_gib, r.reason, r.status, r.reviewed_by, r.reviewed_by_name, r.review_note, r.created_at, r.reviewed_at`

// ListActiveUserIDs 返回收件人 ID 列表；adminsOnly 为 true 时仅返回启用中的平台管理员。
func (d *DB) ListActiveUserIDs(ctx context.Context, adminsOnly bool) ([]int64, error) {
	query := `SELECT id FROM users WHERE disabled = FALSE`
	if adminsOnly {
		query += ` AND is_platform_admin = TRUE`
	}
	query += ` ORDER BY id`
	rows, err := d.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SendMessage 写入一条发送批次，并给每个收件人扇出一条独立消息，全部在单个事务内完成。
func (d *DB) SendMessage(ctx context.Context, b *models.MessageBatch, recipientIDs []int64) (models.MessageBatch, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return models.MessageBatch{}, err
	}
	defer tx.Rollback(ctx)

	var batch models.MessageBatch
	err = tx.QueryRow(ctx, `INSERT INTO message_batches
		(sender_id, sender_name, category, title, content, link, recipient_count)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+batchColumns,
		b.SenderID, b.SenderName, b.Category, b.Title, b.Content, b.Link, len(recipientIDs)).
		Scan(&batch.ID, &batch.SenderID, &batch.SenderName, &batch.Category, &batch.Title,
			&batch.Content, &batch.Link, &batch.RecipientCount, &batch.CreatedAt)
	if err != nil {
		return models.MessageBatch{}, err
	}
	for _, uid := range recipientIDs {
		_, err := tx.Exec(ctx, `INSERT INTO messages
			(batch_id, sender_id, sender_name, recipient_id, category, title, content, link)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			batch.ID, batch.SenderID, batch.SenderName, uid, batch.Category, batch.Title, batch.Content, batch.Link)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" {
				continue // 收件人已删除，跳过
			}
			return models.MessageBatch{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return models.MessageBatch{}, err
	}
	return batch, nil
}

// ListMessages 返回用户收件箱（未读优先，其次按时间倒序）与未读数。
func (d *DB) ListMessages(ctx context.Context, userID int64, limit int) ([]models.Message, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var unread int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE recipient_id=$1 AND read_at IS NULL`, userID).Scan(&unread); err != nil {
		return nil, 0, err
	}
	rows, err := d.pool.Query(ctx, `SELECT `+messageColumns+` FROM messages
		WHERE recipient_id=$1 ORDER BY (read_at IS NOT NULL), id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := []models.Message{}
	for rows.Next() {
		var m models.Message
		if err := rows.Scan(&m.ID, &m.BatchID, &m.SenderID, &m.SenderName, &m.RecipientID,
			&m.Category, &m.Title, &m.Content, &m.Link, &m.ReadAt, &m.CreatedAt); err != nil {
			return nil, 0, err
		}
		list = append(list, m)
	}
	return list, unread, rows.Err()
}

// MarkMessageRead 将本人一条消息标记为已读（保留记录，不删除）。
func (d *DB) MarkMessageRead(ctx context.Context, userID, id int64) error {
	tag, err := d.pool.Exec(ctx, `UPDATE messages SET read_at=now()
		WHERE id=$1 AND recipient_id=$2 AND read_at IS NULL`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMessage 删除本人一条消息。
func (d *DB) DeleteMessage(ctx context.Context, userID, id int64) error {
	tag, err := d.pool.Exec(ctx, `DELETE FROM messages WHERE id=$1 AND recipient_id=$2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearMessages 清空本人消息；onlyRead 为 true 时仅删除已读消息。
func (d *DB) ClearMessages(ctx context.Context, userID int64, onlyRead bool) (int64, error) {
	query := `DELETE FROM messages WHERE recipient_id=$1`
	if onlyRead {
		query += ` AND read_at IS NOT NULL`
	}
	tag, err := d.pool.Exec(ctx, query, userID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ListSentBatches 返回发送批次历史（管理员已发送记录）。
func (d *DB) ListSentBatches(ctx context.Context, senderID int64, limit int) ([]models.MessageBatch, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.pool.Query(ctx, `SELECT `+batchColumns+` FROM message_batches
		WHERE sender_id=$1 ORDER BY id DESC LIMIT $2`, senderID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []models.MessageBatch{}
	for rows.Next() {
		var b models.MessageBatch
		if err := rows.Scan(&b.ID, &b.SenderID, &b.SenderName, &b.Category, &b.Title,
			&b.Content, &b.Link, &b.RecipientCount, &b.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
}

// CreateResourceRequest 创建资源申请单。
func (d *DB) CreateResourceRequest(ctx context.Context, r *models.ResourceRequest) error {
	return d.pool.QueryRow(ctx, `INSERT INTO resource_requests
		(user_id, cpu_milli, mem_mi, storage_gi, gpu_gib, reason)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, status, created_at`,
		r.UserID, r.CPUMilli, r.MemMi, r.StorageGi, r.GPUGi, r.Reason).
		Scan(&r.ID, &r.Status, &r.CreatedAt)
}

// ListResourceRequests 查询资源申请；userID>0 时只看本人，status 非空时按状态过滤。
func (d *DB) ListResourceRequests(ctx context.Context, userID int64, status string) ([]models.ResourceRequest, error) {
	query := `SELECT ` + requestColumns + ` FROM resource_requests r
		LEFT JOIN users u ON u.id = r.user_id WHERE TRUE`
	args := []any{}
	if userID > 0 {
		args = append(args, userID)
		query += ` AND r.user_id = $` + itoa(len(args))
	}
	if status != "" {
		args = append(args, status)
		query += ` AND r.status = $` + itoa(len(args))
	}
	query += ` ORDER BY r.id DESC LIMIT 200`
	rows, err := d.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []models.ResourceRequest{}
	for rows.Next() {
		var r models.ResourceRequest
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.DisplayName, &r.CPUMilli,
			&r.MemMi, &r.StorageGi, &r.GPUGi, &r.Reason, &r.Status, &r.ReviewedBy, &r.ReviewedByName,
			&r.ReviewNote, &r.CreatedAt, &r.ReviewedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// GetResourceRequest 按 ID 获取申请单。
func (d *DB) GetResourceRequest(ctx context.Context, id int64) (models.ResourceRequest, error) {
	var r models.ResourceRequest
	err := d.pool.QueryRow(ctx, `SELECT `+requestColumns+` FROM resource_requests r
		LEFT JOIN users u ON u.id = r.user_id WHERE r.id=$1`, id).
		Scan(&r.ID, &r.UserID, &r.Username, &r.DisplayName, &r.CPUMilli, &r.MemMi,
			&r.StorageGi, &r.GPUGi, &r.Reason, &r.Status, &r.ReviewedBy, &r.ReviewedByName,
			&r.ReviewNote, &r.CreatedAt, &r.ReviewedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ResourceRequest{}, ErrNotFound
	}
	if err != nil {
		return models.ResourceRequest{}, err
	}
	return r, nil
}

// ReviewResourceRequest 原子审批待处理申请单，已审批的返回 ErrConflict。
func (d *DB) ReviewResourceRequest(ctx context.Context, id, reviewerID int64, reviewerName, status, note string) (models.ResourceRequest, error) {
	tag, err := d.pool.Exec(ctx, `UPDATE resource_requests SET status=$1, reviewed_by=$2,
		reviewed_by_name=$3, review_note=$4, reviewed_at=now()
		WHERE id=$5 AND status='pending'`, status, reviewerID, reviewerName, note, id)
	if err != nil {
		return models.ResourceRequest{}, err
	}
	if tag.RowsAffected() == 0 {
		_, err := d.GetResourceRequest(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return models.ResourceRequest{}, ErrNotFound
		}
		if err != nil {
			return models.ResourceRequest{}, err
		}
		return models.ResourceRequest{}, ErrConflict
	}
	return d.GetResourceRequest(ctx, id)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
