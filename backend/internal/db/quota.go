package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"research-platform/backend/internal/models"
)

// QuotaError 表示配额或资源限制校验失败，应由接口层转换为 400 响应。
type QuotaError struct {
	Message string
}

func (e *QuotaError) Error() string { return e.Message }

func quotaErr(msg string) error { return &QuotaError{Message: msg} }

// ConflictError 表示资源状态冲突，应由接口层转换为 409 响应。
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

func conflictErr(msg string) error { return &ConflictError{Message: msg} }

type quotaQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type unitQuota struct {
	CPUMilli  int64
	MemMi     int64
	StorageGi int64
	Disabled  bool
}

// lockUnitQuota 以行锁串行化同一单位内的配额变更，必须作为事务中的第一个锁。
func lockPlatformLimitsTx(ctx context.Context, tx pgx.Tx) (models.PlatformLimits, error) {
	var l models.PlatformLimits
	err := tx.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi,ephemeral_storage_mi,allow_ephemeral FROM settings WHERE id=1 FOR UPDATE`).
		Scan(&l.CPUMilli, &l.MemMi, &l.StorageGi, &l.EphemeralStorageMi, &l.AllowEphemeral)
	return l, err
}

// InitPlatformLimitsIfEmpty 在 settings 行锁事务内初始化平台总资源上限。
func (d *DB) InitPlatformLimitsIfEmpty(ctx context.Context, cpu, mem, storage int64) (models.PlatformLimits, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return models.PlatformLimits{}, err
	}
	defer tx.Rollback(ctx)
	l, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return l, err
	}
	if l.CPUMilli <= 0 && l.MemMi <= 0 {
		l.CPUMilli, l.MemMi = cpu, mem
		if l.StorageGi <= 0 {
			l.StorageGi = storage
		}
		if _, err := tx.Exec(ctx, `UPDATE settings SET cpu_milli=$1,mem_mi=$2,storage_gi=$3 WHERE id=1`,
			l.CPUMilli, l.MemMi, l.StorageGi); err != nil {
			return l, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return l, err
	}
	return l, nil
}

// ReserveUpdatePlatformLimits 在 settings 行锁事务内校验并更新平台总资源上限。
func (d *DB) ReserveUpdatePlatformLimits(ctx context.Context, req models.PlatformLimits) (models.PlatformLimits, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return req, err
	}
	defer tx.Rollback(ctx)
	current, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return req, err
	}
	if req.CPUMilli <= 0 || req.MemMi <= 0 || req.StorageGi <= 0 {
		return req, quotaErr("平台资源上限必须大于 0")
	}
	if req.EphemeralStorageMi <= 0 {
		if req.AllowEphemeral {
			return req, quotaErr("单个临时存储上限必须大于 0")
		}
		req.EphemeralStorageMi = current.EphemeralStorageMi
		if req.EphemeralStorageMi <= 0 {
			req.EphemeralStorageMi = 500
		}
	}
	var cpu, mem, storage int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(cpu_milli),0),COALESCE(sum(mem_mi),0),COALESCE(sum(storage_gi),0) FROM units`).
		Scan(&cpu, &mem, &storage); err != nil {
		return req, err
	}
	if cpu > req.CPUMilli || mem > req.MemMi || storage > req.StorageGi {
		return req, quotaErr("平台上限不能小于已分配给二级单位的资源总量")
	}
	if _, err := tx.Exec(ctx, `UPDATE settings SET cpu_milli=$1,mem_mi=$2,storage_gi=$3,ephemeral_storage_mi=$4,allow_ephemeral=$5 WHERE id=1`,
		req.CPUMilli, req.MemMi, req.StorageGi, req.EphemeralStorageMi, req.AllowEphemeral); err != nil {
		return req, err
	}
	if err := tx.Commit(ctx); err != nil {
		return req, err
	}
	return req, nil
}

// ReserveCreateUnit 在 settings 行锁事务内校验平台总配额并写入单位记录。
func (d *DB) ReserveCreateUnit(ctx context.Context, name, slug, ns, desc string, cpu, mem, storage int64) (*models.Unit, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	var allocatedCPU, allocatedMem, allocatedStorage int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(cpu_milli),0),COALESCE(sum(mem_mi),0),COALESCE(sum(storage_gi),0) FROM units`).
		Scan(&allocatedCPU, &allocatedMem, &allocatedStorage); err != nil {
		return nil, err
	}
	if allocatedCPU+cpu > limits.CPUMilli || allocatedMem+mem > limits.MemMi || allocatedStorage+storage > limits.StorageGi {
		return nil, quotaErr("超出平台剩余可分配资源，请调整上限或先修改平台总资源")
	}
	unit, err := scanUnit(tx.QueryRow(ctx, `INSERT INTO units (name,slug,namespace,description,cpu_milli,mem_mi,storage_gi)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+unitCols, name, slug, ns, desc, cpu, mem, storage))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return unit, nil
}

// DeleteUnitReserved 在 settings/units 行锁事务内校验并删除单位，释放平台配额。
func (d *DB) DeleteUnitReserved(ctx context.Context, id int64) (*models.Unit, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := lockPlatformLimitsTx(ctx, tx); err != nil {
		return nil, err
	}
	if _, err := lockUnitQuota(ctx, tx, id); err != nil {
		return nil, err
	}
	unit, err := scanUnit(tx.QueryRow(ctx, `SELECT `+unitCols+` FROM units WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	var envCount, storageCount, templateCount, customImageCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE unit_id=$1`, id).Scan(&envCount); err != nil {
		return nil, err
	}
	if envCount > 0 {
		return nil, conflictErr("该单位下仍有科研环境，请先删除全部环境再删除单位")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE unit_id=$1`, id).Scan(&storageCount); err != nil {
		return nil, err
	}
	if storageCount > 0 {
		return nil, conflictErr("该单位下仍有共享存储，请先删除全部共享存储再删除单位")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM templates WHERE scope='unit' AND unit_id=$1`, id).Scan(&templateCount); err != nil {
		return nil, err
	}
	if templateCount > 0 {
		return nil, conflictErr("该单位下仍有本单位模板，请先删除全部本单位模板再删除单位")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM custom_images WHERE owner_unit_id=$1 AND status<>'purged'`, id).Scan(&customImageCount); err != nil {
		return nil, err
	}
	if customImageCount > 0 {
		return nil, conflictErr("该单位下仍有自定义镜像，请先删除全部自定义镜像再删除单位")
	}
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET owner_unit_id=NULL WHERE owner_unit_id=$1 AND status='purged'`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM units WHERE id=$1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return unit, nil
}

func lockUnitQuota(ctx context.Context, tx pgx.Tx, unitID int64) (unitQuota, error) {
	var u unitQuota
	err := tx.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi,disabled FROM units WHERE id=$1 FOR UPDATE`, unitID).
		Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.Disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func usageByUnitQ(ctx context.Context, q quotaQueryer, unitID int64) (models.Usage, error) {
	var u models.Usage
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(storage_gi),0) + COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1),0),
		count(*)
		FROM environments WHERE unit_id=$1`, unitID).Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.EnvCount)
	return u, err
}

func usageByUserQ(ctx context.Context, q quotaQueryer, unitID, userID int64) (models.Usage, error) {
	var u models.Usage
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(storage_gi),0) + COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1 AND user_id=$2 AND scope='personal'),0),
		count(*)
		FROM environments WHERE unit_id=$1 AND user_id=$2`, unitID, userID).Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.EnvCount)
	return u, err
}

func sumMemberStorageQ(ctx context.Context, q quotaQueryer, unitID, excludeUserID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(storage_gi),0) FROM memberships
		WHERE unit_id=$1 AND ($2=0 OR user_id<>$2)`, unitID, excludeUserID).Scan(&n)
	return n, err
}

func sumUnitSharedStorageQ(ctx context.Context, q quotaQueryer, unitID, excludeID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(size_gi),0) FROM shared_storages
		WHERE unit_id=$1 AND scope='unit' AND ($2=0 OR id<>$2)`, unitID, excludeID).Scan(&n)
	return n, err
}

func storageByUserExcludingEnvQ(ctx context.Context, q quotaQueryer, unitID, userID, excludeEnvID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(storage_gi) FROM environments WHERE unit_id=$1 AND user_id=$2 AND ($3=0 OR id<>$3)),0)
		+ COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1 AND user_id=$2 AND scope='personal'),0)`,
		unitID, userID, excludeEnvID).Scan(&n)
	return n, err
}

func storageByUnitExcludingEnvQ(ctx context.Context, q quotaQueryer, unitID, excludeEnvID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(storage_gi) FROM environments WHERE unit_id=$1 AND ($2=0 OR id<>$2)),0)
		+ COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1),0)`,
		unitID, excludeEnvID).Scan(&n)
	return n, err
}

func runningUsageByUserExcludingEnvQ(ctx context.Context, q quotaQueryer, unitID, userID, excludeEnvID int64) (int64, int64, error) {
	var cpu, mem int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0)
		FROM environments WHERE unit_id=$1 AND user_id=$2 AND id<>$3`,
		unitID, userID, excludeEnvID).Scan(&cpu, &mem)
	return cpu, mem, err
}

func runningUsageByUnitExcludingEnvQ(ctx context.Context, q quotaQueryer, unitID, excludeEnvID int64) (int64, int64, error) {
	var cpu, mem int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0)
		FROM environments WHERE unit_id=$1 AND id<>$2`,
		unitID, excludeEnvID).Scan(&cpu, &mem)
	return cpu, mem, err
}

// userLimitsQ 返回成员的实际可用配额；未配置个人配额时仅平台管理员可回退到单位上限。
func userLimitsQ(ctx context.Context, q quotaQueryer, unitID, userID int64, unit unitQuota) (cpu, mem, storage int64, err error) {
	var mCPU, mMem, mStorage int64
	var ownerAdmin bool
	if err = q.QueryRow(ctx, `SELECT is_platform_admin FROM users WHERE id=$1`, userID).Scan(&ownerAdmin); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, 0, quotaErr("用户不存在")
		}
		return 0, 0, 0, err
	}
	err = q.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi FROM memberships WHERE unit_id=$1 AND user_id=$2`, unitID, userID).
		Scan(&mCPU, &mMem, &mStorage)
	if err == nil && (mCPU > 0 || mMem > 0 || mStorage > 0) {
		return mCPU, mMem, mStorage, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, 0, err
	}
	if ownerAdmin {
		return unit.CPUMilli, unit.MemMi, unit.StorageGi, nil
	}
	return 0, 0, 0, quotaErr("二级管理员尚未为该用户分配资源上限")
}

func validateSharedStorageForEnvTx(ctx context.Context, tx pgx.Tx, storageID, unitID, userID int64) error {
	if storageID <= 0 {
		return nil
	}
	var stUnit, stUser int64
	var scope string
	err := tx.QueryRow(ctx, `SELECT unit_id,user_id,scope FROM shared_storages WHERE id=$1 FOR SHARE`, storageID).Scan(&stUnit, &stUser, &scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return quotaErr("共享存储不存在或已被删除")
	}
	if err != nil {
		return err
	}
	if stUnit != unitID {
		return quotaErr("共享存储不存在或不属于本单位")
	}
	if scope != "unit" && stUser != userID {
		return quotaErr("共享存储不存在或不属于您")
	}
	return nil
}

const envOperationTTL = 10 * time.Minute

// AcquireEnvironmentOperation 在单位锁事务内获取环境级操作租约，覆盖 DB 预留与后续 K8s 操作。
func (d *DB) AcquireEnvironmentOperation(ctx context.Context, envID int64, op string) (string, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return "", err
	}
	var currentOp, currentToken string
	var startedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT operation,operation_token,operation_started_at FROM environments WHERE id=$1 FOR UPDATE`, envID).
		Scan(&currentOp, &currentToken, &startedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if currentOp != "" && startedAt != nil && time.Since(*startedAt) < envOperationTTL {
		return "", conflictErr("环境正在执行其他操作，请稍后重试")
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if _, err := tx.Exec(ctx, `UPDATE environments SET operation=$2,operation_token=$3,operation_started_at=now(),updated_at=now() WHERE id=$1`,
		envID, op, token); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return token, nil
}

// ReleaseEnvironmentOperation 释放环境级操作租约。
func (d *DB) ReleaseEnvironmentOperation(ctx context.Context, envID int64, token string) error {
	if token == "" {
		return nil
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET operation='',operation_token='',operation_started_at=NULL,updated_at=now()
		WHERE id=$1 AND operation_token=$2`, envID, token); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveEnvironment 在单位行锁事务内重新校验配额并写入环境记录。
func (d *DB) ReserveEnvironment(ctx context.Context, e *models.Environment) (*models.Environment, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	unit, err := lockUnitQuota(ctx, tx, e.UnitID)
	if err != nil {
		return nil, err
	}
	if unit.Disabled {
		return nil, quotaErr("该单位已被禁用")
	}
	limitCPU, limitMem, limitStorage, err := userLimitsQ(ctx, tx, e.UnitID, e.UserID, unit)
	if err != nil {
		return nil, err
	}
	if e.CPUMilli > unit.CPUMilli || e.MemMi > unit.MemMi {
		return nil, quotaErr("单环境规格不能超过单位的资源上限")
	}
	if e.CPUMilli > limitCPU || e.MemMi > limitMem {
		return nil, quotaErr("单个环境的 CPU / 内存不能超过您的个人资源上限")
	}
	if e.RootPV && e.StorageGi > 0 {
		otherUser, err := storageByUserExcludingEnvQ(ctx, tx, e.UnitID, e.UserID, 0)
		if err != nil {
			return nil, err
		}
		if otherUser+e.StorageGi > limitStorage {
			return nil, quotaErr("全部环境的存储总量将超出您的个人存储上限")
		}
		otherUnit, err := storageByUnitExcludingEnvQ(ctx, tx, e.UnitID, 0)
		if err != nil {
			return nil, err
		}
		if otherUnit+e.StorageGi > unit.StorageGi {
			return nil, quotaErr("单位全部环境的存储总量将超出单位存储上限，请联系平台管理员")
		}
	}
	if err := validateSharedStorageForEnvTx(ctx, tx, e.SharedStorageID, e.UnitID, e.UserID); err != nil {
		return nil, err
	}
	env, err := scanEnv(tx.QueryRow(ctx, `INSERT INTO environments
		(name,unit_id,user_id,template_id,namespace,pod_name,pvc_name,ssh_service,vnc_service,coder_service,jupyter_service,image,image_display,image_pinned,custom_image_id,
		cpu_milli,mem_mi,storage_gi,rootpv,graphical,coder_enabled,jupyter_enabled,shm_enabled,shm_mi,ssh_port,vnc_port,coder_port,jupyter_port,ssh_user,ssh_password_enc,vnc_password_enc,coder_password_enc,jupyter_password_enc,desired_state,status,status_message,template_graphical,template_coder_enabled,template_jupyter_enabled,
		shared_storage_id,shared_pvc_name,shared_mount_path,shared_read_only)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43)
		RETURNING `+envCols,
		e.Name, e.UnitID, e.UserID, e.TemplateID, e.Namespace, e.PodName, e.PVCName, e.SSHService, e.VNCService, e.CoderService, e.JupyterService, e.Image, e.ImageDisplay, e.ImagePinned, e.CustomImageID,
		e.CPUMilli, e.MemMi, e.StorageGi, e.RootPV, e.Graphical, e.CoderEnabled, e.JupyterEnabled, e.ShmEnabled, e.ShmMi, e.SSHPort, e.VNCPort, e.CoderPort, e.JupyterPort,
		e.SSHUser, e.SSHPasswordEnc, e.VNCPasswordEnc, e.CoderPasswordEnc, e.JupyterPasswordEnc, e.DesiredState, e.Status, e.StatusMessage,
		e.TemplateGraphical, e.TemplateCoder, e.TemplateJupyter,
		e.SharedStorageID, e.SharedPVCName, e.SharedMountPath, e.SharedReadOnly))
	if err != nil {
		return nil, err
	}
	if err := setEnvServicesTx(ctx, tx, env.ID, e.Services); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d.GetEnvironment(ctx, env.ID)
}

// ReserveEnvironmentStart 锁定单位并二次校验运行中 CPU/内存配额，通过后写入 desired_state=running 作为预留。
func (d *DB) ReserveEnvironmentStart(ctx context.Context, envID int64) (*models.Environment, bool, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		return nil, false, err
	}
	unit, err := lockUnitQuota(ctx, tx, unitID)
	if err != nil {
		return nil, false, err
	}
	env, err := scanEnv(tx.QueryRow(ctx, `SELECT `+envCols+` FROM environments WHERE id=$1 FOR UPDATE`, envID))
	if err != nil {
		return nil, false, err
	}
	if env.DesiredState == "running" && env.Status != "evicted" {
		_ = tx.Rollback(ctx)
		loaded, loadErr := d.GetEnvironment(ctx, envID)
		return loaded, false, loadErr
	}
	if unit.Disabled {
		return nil, false, quotaErr("该单位已被禁用")
	}
	limitCPU, limitMem, _, err := userLimitsQ(ctx, tx, env.UnitID, env.UserID, unit)
	if err != nil {
		return nil, false, err
	}
	if env.CPUMilli > limitCPU || env.MemMi > limitMem {
		return nil, false, quotaErr("该环境的 CPU / 内存已超过所属用户的个人资源上限，请联系二级管理员调整")
	}
	userCPU, userMem, err := runningUsageByUserExcludingEnvQ(ctx, tx, env.UnitID, env.UserID, env.ID)
	if err != nil {
		return nil, false, err
	}
	if userCPU+env.CPUMilli > limitCPU || userMem+env.MemMi > limitMem {
		return nil, false, quotaErr("运行中的 CPU / 内存将超出该用户的个人资源上限，请先停止该用户的其他环境")
	}
	unitCPU, unitMem, err := runningUsageByUnitExcludingEnvQ(ctx, tx, env.UnitID, env.ID)
	if err != nil {
		return nil, false, err
	}
	if unitCPU+env.CPUMilli > unit.CPUMilli || unitMem+env.MemMi > unit.MemMi {
		return nil, false, quotaErr("运行中的 CPU / 内存将超出单位的资源上限，请联系单位系统管理员，停止其他环境")
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET desired_state='running',updated_at=now() WHERE id=$1`, env.ID); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	loaded, err := d.GetEnvironment(ctx, envID)
	return loaded, true, err
}

// ConfirmEnvironmentStarted 在 K8s 启动成功后锁定单位并按操作 token 确认启动状态。
func (d *DB) ConfirmEnvironmentStarted(ctx context.Context, envID int64, token, message string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE environments SET desired_state='running',status='starting',status_message=$2,updated_at=now()
		WHERE id=$1 AND operation_token=$3`, envID, message, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflictErr("环境操作已失效，请重试")
	}
	return tx.Commit(ctx)
}

// RollbackEnvironmentStart 在 K8s 启动失败时按操作 token 回滚启动预留。
func (d *DB) RollbackEnvironmentStart(ctx context.Context, envID int64, token string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET desired_state='stopped',updated_at=now()
		WHERE id=$1 AND operation_token=$2 AND desired_state='running' AND status NOT IN ('starting','running')`,
		envID, token); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReleaseEnvironmentCompute 在环境被驱逐时释放运行中 CPU/内存配额。
func (d *DB) ReleaseEnvironmentCompute(ctx context.Context, envID int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET desired_state='stopped',updated_at=now() WHERE id=$1`, envID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MarkEnvironmentStopped 在 K8s 停止成功后于单位锁事务中按操作 token 释放运行配额并更新状态。
func (d *DB) MarkEnvironmentStopped(ctx context.Context, envID int64, token, statusMessage string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE environments SET desired_state='stopped',status='stopped',status_message=$2,updated_at=now()
		WHERE id=$1 AND operation_token=$3`, envID, statusMessage, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflictErr("环境操作已失效，请重试")
	}
	return tx.Commit(ctx)
}

// DeleteEnvironmentReserved 在单位锁事务中删除环境记录并释放其存储配额。
func (d *DB) DeleteEnvironmentReserved(ctx context.Context, envID int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM environments WHERE id=$1`, envID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteEnvironmentReservedByToken 仅在持有删除操作租约时删除环境记录并释放配额。
func (d *DB) DeleteEnvironmentReservedByToken(ctx context.Context, envID int64, token string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM environments WHERE id=$1 AND operation_token=$2`, envID, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflictErr("环境操作已失效，请重试")
	}
	return tx.Commit(ctx)
}

// UpdateEnvironmentConfigReserved 在单位锁事务内校验存储/规格配额并更新环境配置。
func (d *DB) UpdateEnvironmentConfigReserved(ctx context.Context, id int64, name string, cpu, mem, storage int64, graphical, coderEnabled, jupyterEnabled bool, shmEnabled bool, shmMi int64,
	vncService string, vncPort int32, coderService string, coderPort int32, jupyterService string, jupyterPort int32,
	sshEnc, vncEnc, coderEnc, jupyterEnc, message string, services []models.EnvService,
	sharedStorageID int64, sharedPVCName, sharedMountPath string, sharedReadOnly bool) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, id).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	unit, err := lockUnitQuota(ctx, tx, unitID)
	if err != nil {
		return err
	}
	if unit.Disabled {
		return quotaErr("该单位已被禁用")
	}
	old, err := scanEnv(tx.QueryRow(ctx, `SELECT `+envCols+` FROM environments WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return err
	}
	if old.DesiredState != "stopped" {
		return quotaErr("只能在环境停止后编辑")
	}
	limitCPU, limitMem, limitStorage, err := userLimitsQ(ctx, tx, old.UnitID, old.UserID, unit)
	if err != nil {
		return err
	}
	if cpu > limitCPU || mem > limitMem {
		return quotaErr("单个环境的 CPU / 内存不能超过所属用户的个人资源上限")
	}
	if old.RootPV {
		if storage < old.StorageGi {
			return quotaErr("存储只能增加，不能减少")
		}
		otherUser, err := storageByUserExcludingEnvQ(ctx, tx, old.UnitID, old.UserID, id)
		if err != nil {
			return err
		}
		if otherUser+storage > limitStorage {
			return quotaErr("全部环境的存储总量将超出所属用户的个人存储上限")
		}
		otherUnit, err := storageByUnitExcludingEnvQ(ctx, tx, old.UnitID, id)
		if err != nil {
			return err
		}
		if otherUnit+storage > unit.StorageGi {
			return quotaErr("单位全部环境的存储总量将超出单位存储上限")
		}
	}
	if err := validateSharedStorageForEnvTx(ctx, tx, sharedStorageID, old.UnitID, old.UserID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET
		name=$2,cpu_milli=$3,mem_mi=$4,storage_gi=$5,graphical=$6,coder_enabled=$7,jupyter_enabled=$8,shm_enabled=$9,shm_mi=$10,
		vnc_service=$11,vnc_port=$12,coder_service=$13,coder_port=$14,jupyter_service=$15,jupyter_port=$16,
		ssh_password_enc=$17,vnc_password_enc=$18,coder_password_enc=$19,jupyter_password_enc=$20,status_message=$21,updated_at=now(),
		shared_storage_id=$22,shared_pvc_name=$23,shared_mount_path=$24,shared_read_only=$25
		WHERE id=$1`,
		id, name, cpu, mem, storage, graphical, coderEnabled, jupyterEnabled, shmEnabled, shmMi,
		vncService, vncPort, coderService, coderPort, jupyterService, jupyterPort, sshEnc, vncEnc, coderEnc, jupyterEnc, message,
		sharedStorageID, sharedPVCName, sharedMountPath, sharedReadOnly); err != nil {
		return err
	}
	if err := setEnvServicesTx(ctx, tx, id, services); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RollbackEnvironmentStorage 在 PVC 扩容失败时回滚环境存储预留。
func (d *DB) RollbackEnvironmentStorage(ctx context.Context, envID, oldStorage, newStorage int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE environments SET storage_gi=$2,updated_at=now() WHERE id=$1 AND storage_gi=$3`, envID, oldStorage, newStorage); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveSharedStorage 在单位锁事务内校验个人/单位共享存储配额并写入预留记录。
func (d *DB) ReserveSharedStorage(ctx context.Context, s *models.SharedStorage) (*models.SharedStorage, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	unit, err := lockUnitQuota(ctx, tx, s.UnitID)
	if err != nil {
		return nil, err
	}
	if unit.Disabled {
		return nil, quotaErr("该单位已被禁用")
	}
	if s.Scope == "unit" {
		var role string
		if err := tx.QueryRow(ctx, `SELECT role FROM memberships WHERE unit_id=$1 AND user_id=$2`, s.UnitID, s.UserID).Scan(&role); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, quotaErr("需要二级管理员权限")
			}
			return nil, err
		}
		if role != "unit_admin" {
			return nil, quotaErr("需要二级管理员权限")
		}
		allocated, err := sumMemberStorageQ(ctx, tx, s.UnitID, 0)
		if err != nil {
			return nil, err
		}
		unitShared, err := sumUnitSharedStorageQ(ctx, tx, s.UnitID, 0)
		if err != nil {
			return nil, err
		}
		if allocated+unitShared+s.SizeGi > unit.StorageGi {
			return nil, quotaErr("共享存储容量将超出单位可用存储配额（存储配额不可超分）")
		}
	} else {
		var memberStorage int64
		if err := tx.QueryRow(ctx, `SELECT storage_gi FROM memberships WHERE unit_id=$1 AND user_id=$2`, s.UnitID, s.UserID).Scan(&memberStorage); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, quotaErr("您尚未加入任何单位，请联系管理员")
			}
			return nil, err
		}
		if memberStorage <= 0 {
			return nil, quotaErr("二级管理员尚未为您分配存储额度")
		}
		userUsage, err := usageByUserQ(ctx, tx, s.UnitID, s.UserID)
		if err != nil {
			return nil, err
		}
		if userUsage.StorageGi+s.SizeGi > memberStorage {
			return nil, quotaErr("共享存储容量将超出您的个人存储上限")
		}
		unitUsage, err := usageByUnitQ(ctx, tx, s.UnitID)
		if err != nil {
			return nil, err
		}
		if unitUsage.StorageGi+s.SizeGi > unit.StorageGi {
			return nil, quotaErr("共享存储容量将超出单位存储上限，请联系平台管理员")
		}
	}
	rec, err := scanSharedStorage(tx.QueryRow(ctx, `INSERT INTO shared_storages (user_id,unit_id,name,pvc_name,namespace,size_gi,scope)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+sharedStorageCols,
		s.UserID, s.UnitID, s.Name, s.PVCName, s.Namespace, s.SizeGi, s.Scope))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rec, nil
}

// ReserveSharedStorageSize 在单位锁事务内校验扩容增量并先写入预留容量。
func (d *DB) ReserveSharedStorageSize(ctx context.Context, id, newSize int64) (*models.SharedStorage, int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM shared_storages WHERE id=$1`, id).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	unit, err := lockUnitQuota(ctx, tx, unitID)
	if err != nil {
		return nil, 0, err
	}
	if unit.Disabled {
		return nil, 0, quotaErr("该单位已被禁用")
	}
	rec, err := scanSharedStorage(tx.QueryRow(ctx, `SELECT `+sharedStorageCols+` FROM shared_storages WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, 0, err
	}
	if newSize <= rec.SizeGi {
		return nil, 0, quotaErr("共享存储只能扩容，不能缩小或保持不变")
	}
	oldSize := rec.SizeGi
	delta := newSize - rec.SizeGi
	if rec.Scope == "unit" {
		allocated, err := sumMemberStorageQ(ctx, tx, rec.UnitID, 0)
		if err != nil {
			return nil, 0, err
		}
		unitShared, err := sumUnitSharedStorageQ(ctx, tx, rec.UnitID, rec.ID)
		if err != nil {
			return nil, 0, err
		}
		if allocated+unitShared+newSize > unit.StorageGi {
			return nil, 0, quotaErr("扩容后将超出单位可用存储配额（存储配额不可超分）")
		}
	} else {
		var memberStorage int64
		if err := tx.QueryRow(ctx, `SELECT storage_gi FROM memberships WHERE unit_id=$1 AND user_id=$2`, rec.UnitID, rec.UserID).Scan(&memberStorage); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, 0, quotaErr("您不属于该共享存储所属单位")
			}
			return nil, 0, err
		}
		userUsage, err := usageByUserQ(ctx, tx, rec.UnitID, rec.UserID)
		if err != nil {
			return nil, 0, err
		}
		if userUsage.StorageGi+delta > memberStorage {
			return nil, 0, quotaErr("扩容后将超出您的个人存储上限")
		}
		unitUsage, err := usageByUnitQ(ctx, tx, rec.UnitID)
		if err != nil {
			return nil, 0, err
		}
		if unitUsage.StorageGi+delta > unit.StorageGi {
			return nil, 0, quotaErr("扩容后将超出单位存储上限，请联系平台管理员")
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE shared_storages SET size_gi=$2 WHERE id=$1`, id, newSize); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	rec.SizeGi = newSize
	return rec, oldSize, nil
}

// ReserveEnvPort 在单位/环境锁事务内校验自定义端口数量上限并预留记录。
func (d *DB) ReserveEnvPort(ctx context.Context, envID int64, containerPort int32, svcName, protocol string, max int) (*models.EnvPort, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return nil, err
	}
	var locked int64
	if err := tx.QueryRow(ctx, `SELECT id FROM environments WHERE id=$1 FOR UPDATE`, envID).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM env_ports WHERE env_id=$1`, envID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= max {
		return nil, quotaErr(fmt.Sprintf("每个环境最多添加 %d 个自定义端口映射", max))
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM env_ports WHERE env_id=$1 AND container_port=$2 AND protocol=$3)`,
		envID, containerPort, protocol).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, quotaErr("该容器端口映射已存在")
	}
	p, err := scanEnvPort(tx.QueryRow(ctx, `INSERT INTO env_ports (env_id,container_port,node_port,service_name,protocol)
		VALUES ($1,$2,0,$3,$4) RETURNING `+envPortCols, envID, containerPort, svcName, protocol))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

// DeleteEnvPortReserved 在单位/环境锁事务内删除端口预留记录（失败回滚使用）。
func (d *DB) DeleteEnvPortReserved(ctx context.Context, envID, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM environments WHERE id=$1`, envID).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM env_ports WHERE env_id=$1 AND id=$2`, envID, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateUserAndRolesReserved 锁定用户涉及的单位后同步平台角色变更，防并发降级导致单位无管理员。
func (d *DB) UpdateUserAndRolesReserved(ctx context.Context, id int64, displayName, email string, isAdmin, disabled bool, password, role string, syncRole bool) error {
	var pw any
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		pw = string(hash)
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if syncRole && role != "unit_admin" {
		rows, err := tx.Query(ctx, `SELECT m.unit_id, m.role, un.name FROM memberships m JOIN units un ON un.id=m.unit_id WHERE m.user_id=$1 ORDER BY m.unit_id`, id)
		if err != nil {
			return err
		}
		type ms struct {
			unitID int64
			role   string
			name   string
		}
		var list []ms
		for rows.Next() {
			var x ms
			if err := rows.Scan(&x.unitID, &x.role, &x.name); err != nil {
				rows.Close()
				return err
			}
			list = append(list, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, x := range list {
			if _, err := lockUnitQuota(ctx, tx, x.unitID); err != nil {
				return err
			}
		}
		for _, x := range list {
			if x.role != "unit_admin" {
				continue
			}
			var admins int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE unit_id=$1 AND role='unit_admin'`, x.unitID).Scan(&admins); err != nil {
				return err
			}
			if admins <= 1 {
				return quotaErr(fmt.Sprintf("单位「%s」至少需要保留一名二级管理员", x.name))
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET
		display_name=$2, email=$3, is_platform_admin=$4, disabled=$5,
		password_hash=COALESCE($6, password_hash) WHERE id=$1`,
		id, displayName, email, isAdmin, disabled, pw); err != nil {
		return err
	}
	if syncRole {
		if _, err := tx.Exec(ctx, `UPDATE memberships SET role=$2 WHERE user_id=$1`, id, role); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// DeleteUserReserved 锁定用户涉及的各级单位后重新校验并删除用户，释放成员配额。
func (d *DB) DeleteUserReserved(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT unit_id FROM memberships WHERE user_id=$1 ORDER BY unit_id`, id)
	if err != nil {
		return err
	}
	var unitIDs []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			rows.Close()
			return err
		}
		unitIDs = append(unitIDs, uid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, uid := range unitIDs {
		if _, err := lockUnitQuota(ctx, tx, uid); err != nil {
			return err
		}
	}
	var lastAdminUnit string
	err = tx.QueryRow(ctx, `SELECT un.name
		FROM memberships m JOIN units un ON un.id=m.unit_id
		WHERE m.user_id=$1 AND m.role='unit_admin'
		  AND (SELECT count(*) FROM memberships m2 WHERE m2.unit_id=m.unit_id AND m2.role='unit_admin') <= 1
		ORDER BY m.unit_id LIMIT 1`, id).Scan(&lastAdminUnit)
	if err == nil {
		return conflictErr(fmt.Sprintf("该用户是单位「%s」唯一/最后一名二级管理员，请先为该单位设置其他二级管理员后再删除", lastAdminUnit))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var envCount, personalStorageCount, unitStorageCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE user_id=$1`, id).Scan(&envCount); err != nil {
		return err
	}
	if envCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有 %d 个科研环境，请先在「科研环境」中删除后再删除用户", envCount))
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE user_id=$1 AND scope='personal'`, id).Scan(&personalStorageCount); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE user_id=$1 AND scope='unit'`, id).Scan(&unitStorageCount); err != nil {
		return err
	}
	if personalStorageCount > 0 && unitStorageCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有个人共享存储 %d 个、单位共享存储 %d 个，请先全部删除后再删除用户", personalStorageCount, unitStorageCount))
	}
	if personalStorageCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有 %d 个个人共享存储，请先删除后再删除用户", personalStorageCount))
	}
	if unitStorageCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有 %d 个单位共享存储，请先处理后再删除用户", unitStorageCount))
	}
	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RollbackSharedStorageSize 在 PVC 扩容失败时回滚共享存储容量预留。
func (d *DB) RollbackSharedStorageSize(ctx context.Context, id, oldSize, newSize int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM shared_storages WHERE id=$1`, id).Scan(&unitID); err != nil {
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE shared_storages SET size_gi=$2 WHERE id=$1 AND size_gi=$3`, id, oldSize, newSize); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveCreateMember 在单位锁事务内校验成员配额并创建用户与成员关系。
func (d *DB) ReserveCreateMember(ctx context.Context, unitID int64, username, password, displayName, email, role string, cpu, mem, storage int64) (*models.User, *models.Membership, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	unit, err := lockUnitQuota(ctx, tx, unitID)
	if err != nil {
		return nil, nil, err
	}
	if unit.Disabled {
		return nil, nil, quotaErr("该单位已被禁用")
	}
	if cpu > unit.CPUMilli || mem > unit.MemMi || storage > unit.StorageGi {
		return nil, nil, quotaErr("成员资源上限不能超过单位资源上限")
	}
	allocated, err := sumMemberStorageQ(ctx, tx, unitID, 0)
	if err != nil {
		return nil, nil, err
	}
	unitShared, err := sumUnitSharedStorageQ(ctx, tx, unitID, 0)
	if err != nil {
		return nil, nil, err
	}
	if allocated+unitShared+storage > unit.StorageGi {
		return nil, nil, quotaErr("成员存储配额合计将超出单位存储上限（存储配额不可超分）")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, err
	}
	user, err := scanUser(tx.QueryRow(ctx, `INSERT INTO users (username,password_hash,display_name,email,is_platform_admin)
		VALUES ($1,$2,$3,$4,FALSE) RETURNING `+userCols, username, string(hash), displayName, email))
	if err != nil {
		return nil, nil, err
	}
	var m models.Membership
	err = tx.QueryRow(ctx, `INSERT INTO memberships (unit_id,user_id,role,cpu_milli,mem_mi,storage_gi)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id,unit_id,user_id,role,cpu_milli,mem_mi,storage_gi,created_at`,
		unitID, user.ID, role, cpu, mem, storage).
		Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	m.Username = user.Username
	m.DisplayName = user.DisplayName
	return user, &m, nil
}

// ReserveUpdateMember 在单位锁事务内校验并更新成员配额/角色，同时更新密码与显示名称。
func (d *DB) ReserveUpdateMember(ctx context.Context, unitID, userID int64, role string, cpu, mem, storage int64, password, displayName string) (*models.Membership, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	unit, err := lockUnitQuota(ctx, tx, unitID)
	if err != nil {
		return nil, err
	}
	if unit.Disabled {
		return nil, quotaErr("该单位已被禁用")
	}
	if cpu > unit.CPUMilli || mem > unit.MemMi || storage > unit.StorageGi {
		return nil, quotaErr("成员资源上限不能超过单位资源上限")
	}
	var m models.Membership
	err = tx.QueryRow(ctx, `SELECT id,unit_id,user_id,role,cpu_milli,mem_mi,storage_gi,created_at
		FROM memberships WHERE unit_id=$1 AND user_id=$2 FOR UPDATE`, unitID, userID).
		Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	allocated, err := sumMemberStorageQ(ctx, tx, unitID, userID)
	if err != nil {
		return nil, err
	}
	unitShared, err := sumUnitSharedStorageQ(ctx, tx, unitID, 0)
	if err != nil {
		return nil, err
	}
	if allocated+unitShared+storage > unit.StorageGi {
		return nil, quotaErr("成员存储配额合计将超出单位存储上限（存储配额不可超分）")
	}
	usage, err := usageByUserQ(ctx, tx, unitID, userID)
	if err != nil {
		return nil, err
	}
	if cpu < usage.CPUMilli || mem < usage.MemMi || storage < usage.StorageGi {
		return nil, quotaErr("新的用户上限不能低于该用户当前运行中的 CPU/内存用量及全部环境存储总量")
	}
	if m.Role == "unit_admin" && role != "unit_admin" {
		var admins int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE unit_id=$1 AND role='unit_admin'`, unitID).Scan(&admins); err != nil {
			return nil, err
		}
		if admins <= 1 {
			return nil, quotaErr("单位至少需要保留一名二级管理员")
		}
	}
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, userID, string(hash)); err != nil {
			return nil, err
		}
	}
	if displayName != "" {
		if _, err := tx.Exec(ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, userID, displayName); err != nil {
			return nil, err
		}
	}
	err = tx.QueryRow(ctx, `UPDATE memberships SET role=$3,cpu_milli=$4,mem_mi=$5,storage_gi=$6
		WHERE unit_id=$1 AND user_id=$2
		RETURNING id,unit_id,user_id,role,cpu_milli,mem_mi,storage_gi,created_at`,
		unitID, userID, role, cpu, mem, storage).
		Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &m, nil
}

// ReserveUpdateUnitLimits 在单位锁事务内校验配额并预留新的单位上限；返回更新后与旧单位信息用于失败回滚。
func (d *DB) ReserveUpdateUnitLimits(ctx context.Context, id int64, name, desc string, cpu, mem, storage int64, disabled bool) (updated, old *models.Unit, err error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	platform, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	if _, err := lockUnitQuota(ctx, tx, id); err != nil {
		return nil, nil, err
	}
	oldUnit, err := scanUnit(tx.QueryRow(ctx, `SELECT `+unitCols+` FROM units WHERE id=$1`, id))
	if err != nil {
		return nil, nil, err
	}
	if cpu <= 0 || mem <= 0 || storage <= 0 {
		return nil, nil, quotaErr("CPU / 内存 / 存储上限必须大于 0")
	}
	usage, err := usageByUnitQ(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	if cpu < usage.CPUMilli || mem < usage.MemMi || storage < usage.StorageGi {
		return nil, nil, quotaErr("新的上限不能低于该单位当前运行中的 CPU/内存用量及全部环境存储总量")
	}
	allocated, err := sumMemberStorageQ(ctx, tx, id, 0)
	if err != nil {
		return nil, nil, err
	}
	unitShared, err := sumUnitSharedStorageQ(ctx, tx, id, 0)
	if err != nil {
		return nil, nil, err
	}
	if storage < allocated+unitShared {
		return nil, nil, quotaErr("存储上限不能低于已分配给成员的存储配额与单位共享存储容量合计")
	}
	var otherCPU, otherMem, otherStorage int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(cpu_milli),0),COALESCE(sum(mem_mi),0),COALESCE(sum(storage_gi),0) FROM units WHERE id<>$1`, id).
		Scan(&otherCPU, &otherMem, &otherStorage); err != nil {
		return nil, nil, err
	}
	if otherCPU+cpu > platform.CPUMilli || otherMem+mem > platform.MemMi || otherStorage+storage > platform.StorageGi {
		return nil, nil, quotaErr("超出平台剩余可分配资源")
	}
	if _, err := tx.Exec(ctx, `UPDATE units SET name=$2,description=$3,cpu_milli=$4,mem_mi=$5,storage_gi=$6,disabled=$7 WHERE id=$1`,
		id, name, desc, cpu, mem, storage, disabled); err != nil {
		return nil, nil, err
	}
	updatedUnit, err := scanUnit(tx.QueryRow(ctx, `SELECT `+unitCols+` FROM units WHERE id=$1`, id))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return updatedUnit, oldUnit, nil
}

// RollbackUnitLimits 在 K8s 配额更新失败时恢复单位上限预留。
func (d *DB) RollbackUnitLimits(ctx context.Context, old *models.Unit) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockUnitQuota(ctx, tx, old.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE units SET name=$2,description=$3,cpu_milli=$4,mem_mi=$5,storage_gi=$6,disabled=$7 WHERE id=$1`,
		old.ID, old.Name, old.Description, old.CPUMilli, old.MemMi, old.StorageGi, old.Disabled); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteMemberReserved 在单位锁事务内重新校验并删除成员，释放其配额预留。
func (d *DB) DeleteMemberReserved(ctx context.Context, unitID, userID int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	var role string
	err = tx.QueryRow(ctx, `SELECT role FROM memberships WHERE unit_id=$1 AND user_id=$2 FOR UPDATE`, unitID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var envCount, storageCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE unit_id=$1 AND user_id=$2`, unitID, userID).Scan(&envCount); err != nil {
		return err
	}
	if envCount > 0 {
		return conflictErr("该用户在本单位仍有科研环境，请先删除其环境")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE unit_id=$1 AND user_id=$2`, unitID, userID).Scan(&storageCount); err != nil {
		return err
	}
	if storageCount > 0 {
		return conflictErr("该用户在本单位仍有共享存储，请先让其删除共享存储")
	}
	if role == "unit_admin" {
		var admins int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE unit_id=$1 AND role='unit_admin'`, unitID).Scan(&admins); err != nil {
			return err
		}
		if admins <= 1 {
			return quotaErr("单位至少需要保留一名二级管理员")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM memberships WHERE unit_id=$1 AND user_id=$2`, unitID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteSharedStorageReserved 在单位锁事务中重新校验挂载引用后删除共享存储并释放配额。
func (d *DB) DeleteSharedStorageReserved(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var unitID int64
	if err := tx.QueryRow(ctx, `SELECT unit_id FROM shared_storages WHERE id=$1`, id).Scan(&unitID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := lockUnitQuota(ctx, tx, unitID); err != nil {
		return err
	}
	var locked int64
	if err := tx.QueryRow(ctx, `SELECT id FROM shared_storages WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	var used int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE shared_storage_id=$1`, id).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return conflictErr("该共享存储仍被环境挂载，请先解除挂载后再删除")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM shared_storages WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
