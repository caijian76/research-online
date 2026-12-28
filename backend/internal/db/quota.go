package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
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

// lockPlatformLimitsTx 锁定平台配额行，串行化所有配额变更事务。
func lockPlatformLimitsTx(ctx context.Context, tx pgx.Tx) (models.PlatformLimits, error) {
	var l models.PlatformLimits
	err := tx.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi,ephemeral_storage_mi,allow_ephemeral,max_env_cpu_milli,max_env_mem_mi,max_env_storage_gi,cpu_overcommit_ratio,mem_overcommit_ratio FROM settings WHERE id=1 FOR UPDATE`).
		Scan(&l.CPUMilli, &l.MemMi, &l.StorageGi, &l.EphemeralStorageMi, &l.AllowEphemeral, &l.MaxEnvCPUMilli, &l.MaxEnvMemMi, &l.MaxEnvStorageGi, &l.CPUOvercommitRatio, &l.MemOvercommitRatio)
	return l, err
}

func lockQuotaTx(ctx context.Context, tx pgx.Tx) error {
	_, err := lockPlatformLimitsTx(ctx, tx)
	return err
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
	if req.MaxEnvCPUMilli <= 0 || req.MaxEnvMemMi <= 0 || req.MaxEnvStorageGi <= 0 {
		return req, quotaErr("单环境 CPU / 内存 / 存储上限必须大于 0")
	}
	if math.IsNaN(req.CPUOvercommitRatio) || math.IsInf(req.CPUOvercommitRatio, 0) || req.CPUOvercommitRatio < 1 || req.CPUOvercommitRatio > 5 {
		return req, quotaErr("CPU 超分率必须在 1 到 5 之间")
	}
	if math.IsNaN(req.MemOvercommitRatio) || math.IsInf(req.MemOvercommitRatio, 0) || req.MemOvercommitRatio < 1 || req.MemOvercommitRatio > 5 {
		return req, quotaErr("内存超分率必须在 1 到 5 之间")
	}
	req.CPUOvercommitRatio = math.Round(req.CPUOvercommitRatio*10) / 10
	req.MemOvercommitRatio = math.Round(req.MemOvercommitRatio*10) / 10
	if req.EphemeralStorageMi <= 0 {
		if req.AllowEphemeral {
			return req, quotaErr("单个临时存储上限必须大于 0")
		}
		req.EphemeralStorageMi = current.EphemeralStorageMi
		if req.EphemeralStorageMi <= 0 {
			req.EphemeralStorageMi = 500
		}
	}
	cpu, mem, storage, err := platformAllocatedQ(ctx, tx)
	if err != nil {
		return req, err
	}
	if cpu > req.CPUMilli || mem > req.MemMi || storage > req.StorageGi {
		return req, quotaErr("平台上限不能小于已分配给用户与公共共享存储的资源总量")
	}
	if _, err := tx.Exec(ctx, `UPDATE settings SET cpu_milli=$1,mem_mi=$2,storage_gi=$3,ephemeral_storage_mi=$4,allow_ephemeral=$5,max_env_cpu_milli=$6,max_env_mem_mi=$7,max_env_storage_gi=$8,cpu_overcommit_ratio=$9,mem_overcommit_ratio=$10 WHERE id=1`,
		req.CPUMilli, req.MemMi, req.StorageGi, req.EphemeralStorageMi, req.AllowEphemeral, req.MaxEnvCPUMilli, req.MaxEnvMemMi, req.MaxEnvStorageGi, req.CPUOvercommitRatio, req.MemOvercommitRatio); err != nil {
		return req, err
	}
	if err := tx.Commit(ctx); err != nil {
		return req, err
	}
	return req, nil
}

// platformAllocatedQ 返回所有用户配额与公共共享存储容量之和。
func (d *DB) GetPlatformAllocated(ctx context.Context) (models.PlatformLimits, error) {
	cpu, mem, storage, err := platformAllocatedQ(ctx, d.pool)
	if err != nil {
		return models.PlatformLimits{}, err
	}
	return models.PlatformLimits{CPUMilli: cpu, MemMi: mem, StorageGi: storage}, nil
}

func platformAllocatedQ(ctx context.Context, q quotaQueryer) (int64, int64, int64, error) {
	var cpu, mem, storage int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE((SELECT SUM(cpu_milli) FROM users),0),
		COALESCE((SELECT SUM(mem_mi) FROM users),0),
		COALESCE((SELECT SUM(storage_gi) FROM users),0) + COALESCE((SELECT SUM(size_gi) FROM shared_storages WHERE scope='public'),0)`).
		Scan(&cpu, &mem, &storage)
	return cpu, mem, storage, err
}

func usageByUserQ(ctx context.Context, q quotaQueryer, userID int64) (models.Usage, error) {
	var u models.Usage
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(storage_gi),0) + COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE user_id=$2 AND scope='personal'),0),
		count(*)
		FROM environments WHERE user_id=$1`, userID, userID).Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.EnvCount)
	return u, err
}

func storageByUserExcludingEnvQ(ctx context.Context, q quotaQueryer, userID, excludeEnvID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(storage_gi) FROM environments WHERE user_id=$1 AND ($2=0 OR id<>$2)),0)
		+ COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE user_id=$1 AND scope='personal'),0)`,
		userID, excludeEnvID).Scan(&n)
	return n, err
}

func runningUsageByUserExcludingEnvQ(ctx context.Context, q quotaQueryer, userID, excludeEnvID int64) (int64, int64, error) {
	var cpu, mem int64
	err := q.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0)
		FROM environments WHERE user_id=$1 AND id<>$2`,
		userID, excludeEnvID).Scan(&cpu, &mem)
	return cpu, mem, err
}

// userLimitsQ 返回用户个人配额。
func userLimitsQ(ctx context.Context, q quotaQueryer, userID int64) (cpu, mem, storage int64, err error) {
	err = q.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi FROM users WHERE id=$1`, userID).
		Scan(&cpu, &mem, &storage)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, 0, quotaErr("用户不存在")
	}
	if err != nil {
		return 0, 0, 0, err
	}
	return cpu, mem, storage, nil
}

func validateSharedStorageForEnvTx(ctx context.Context, tx pgx.Tx, storageID, userID int64) error {
	if storageID <= 0 {
		return nil
	}
	var stUser int64
	var scope string
	err := tx.QueryRow(ctx, `SELECT user_id,scope FROM shared_storages WHERE id=$1 FOR SHARE`, storageID).Scan(&stUser, &scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return quotaErr("共享存储不存在或已被删除")
	}
	if err != nil {
		return err
	}
	if scope != "public" && stUser != userID {
		return quotaErr("共享存储不存在或不属于您")
	}
	return nil
}

const EnvOperationTTL = 10 * time.Minute

// AcquireEnvironmentOperation 在团队锁事务内获取环境级操作租约，覆盖 DB 预留与后续 K8s 操作。
func (d *DB) AcquireEnvironmentOperation(ctx context.Context, envID int64, op string) (string, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var currentOp, currentToken string
	var startedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT operation,operation_token,operation_started_at FROM environments WHERE id=$1 FOR UPDATE`, envID).
		Scan(&currentOp, &currentToken, &startedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if currentOp != "" && startedAt != nil && time.Since(*startedAt) < EnvOperationTTL {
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
	if _, err := tx.Exec(ctx, `UPDATE environments SET operation='',operation_token='',operation_started_at=NULL,updated_at=now()
		WHERE id=$1 AND operation_token=$2`, envID, token); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveEnvironment 在团队行锁事务内重新校验配额并写入环境记录。
func (d *DB) ReserveEnvironment(ctx context.Context, e *models.Environment) (*models.Environment, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	if e.CPUMilli > limits.MaxEnvCPUMilli {
		return nil, quotaErr(fmt.Sprintf("单环境 CPU 不能超过平台单环境上限 %g 核", float64(limits.MaxEnvCPUMilli)/1000))
	}
	if e.MemMi > limits.MaxEnvMemMi {
		return nil, quotaErr(fmt.Sprintf("单环境内存不能超过平台单环境上限 %g GiB", float64(limits.MaxEnvMemMi)/1024))
	}
	if e.RootPV && e.StorageGi > limits.MaxEnvStorageGi {
		return nil, quotaErr(fmt.Sprintf("单环境存储不能超过平台单环境上限 %d GiB", limits.MaxEnvStorageGi))
	}
	limitCPU, limitMem, limitStorage, err := userLimitsQ(ctx, tx, e.UserID)
	if err != nil {
		return nil, err
	}
	if limitCPU <= 0 && limitMem <= 0 && limitStorage <= 0 {
		return nil, quotaErr("管理员尚未为您分配资源上限")
	}
	if e.CPUMilli > limitCPU || e.MemMi > limitMem {
		return nil, quotaErr("单个环境的 CPU / 内存不能超过您的个人资源上限")
	}
	if e.RootPV && e.StorageGi > 0 {
		otherUser, err := storageByUserExcludingEnvQ(ctx, tx, e.UserID, 0)
		if err != nil {
			return nil, err
		}
		if otherUser+e.StorageGi > limitStorage {
			return nil, quotaErr("全部环境的存储总量将超出您的个人存储上限")
		}
	}
	if err := validateSharedStorageForEnvTx(ctx, tx, e.SharedStorageID, e.UserID); err != nil {
		return nil, err
	}
	env, err := scanEnv(tx.QueryRow(ctx, `INSERT INTO environments
		(name,user_id,template_id,namespace,pod_name,pvc_name,ssh_service,vnc_service,coder_service,jupyter_service,image,image_display,image_pinned,custom_image_id,
		cpu_milli,mem_mi,storage_gi,rootpv,graphical,coder_enabled,jupyter_enabled,shm_enabled,shm_mi,ssh_port,vnc_port,coder_port,jupyter_port,ssh_user,ssh_password_enc,vnc_password_enc,coder_password_enc,jupyter_password_enc,desired_state,status,status_message,template_graphical,template_coder_enabled,template_jupyter_enabled,
		shared_storage_id,shared_pvc_name,shared_mount_path,shared_read_only)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42)
		RETURNING `+envCols,
		e.Name, e.UserID, e.TemplateID, e.Namespace, e.PodName, e.PVCName, e.SSHService, e.VNCService, e.CoderService, e.JupyterService, e.Image, e.ImageDisplay, e.ImagePinned, e.CustomImageID,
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

// ReserveEnvironmentStart 锁定团队并二次校验运行中 CPU/内存配额，通过后写入 desired_state=running 作为预留。
func (d *DB) ReserveEnvironmentStart(ctx context.Context, envID int64) (*models.Environment, bool, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)
	if err := lockQuotaTx(ctx, tx); err != nil {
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
	limitCPU, limitMem, _, err := userLimitsQ(ctx, tx, env.UserID)
	if err != nil {
		return nil, false, err
	}
	if env.CPUMilli > limitCPU || env.MemMi > limitMem {
		return nil, false, quotaErr("该环境的 CPU / 内存已超过所属用户的个人资源上限，请联系管理员调整")
	}
	userCPU, userMem, err := runningUsageByUserExcludingEnvQ(ctx, tx, env.UserID, env.ID)
	if err != nil {
		return nil, false, err
	}
	if userCPU+env.CPUMilli > limitCPU || userMem+env.MemMi > limitMem {
		return nil, false, quotaErr("运行中的 CPU / 内存将超出该用户的个人资源上限，请先停止该用户的其他环境")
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

// ConfirmEnvironmentStarted 在 K8s 启动成功后锁定团队并按操作 token 确认启动状态。
func (d *DB) ConfirmEnvironmentStarted(ctx context.Context, envID int64, token, message string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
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
	if _, err := tx.Exec(ctx, `UPDATE environments SET desired_state='stopped',updated_at=now() WHERE id=$1`, envID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MarkEnvironmentStopped 在 K8s 停止成功后于团队锁事务中按操作 token 释放运行配额并更新状态。
func (d *DB) MarkEnvironmentStopped(ctx context.Context, envID int64, token, statusMessage string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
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

// DeleteEnvironmentReserved 在团队锁事务中删除环境记录并释放其存储配额。
func (d *DB) DeleteEnvironmentReserved(ctx context.Context, envID int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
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
	tag, err := tx.Exec(ctx, `DELETE FROM environments WHERE id=$1 AND operation_token=$2`, envID, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return conflictErr("环境操作已失效，请重试")
	}
	return tx.Commit(ctx)
}

// UpdateEnvironmentConfigReserved 在团队锁事务内校验存储/规格配额并更新环境配置。
func (d *DB) UpdateEnvironmentConfigReserved(ctx context.Context, id int64, name string, cpu, mem, storage int64, graphical, coderEnabled, jupyterEnabled bool, shmEnabled bool, shmMi int64,
	vncService string, vncPort int32, coderService string, coderPort int32, jupyterService string, jupyterPort int32,
	sshEnc, vncEnc, coderEnc, jupyterEnc, message string, services []models.EnvService,
	sharedStorageID int64, sharedPVCName, sharedMountPath string, sharedReadOnly bool) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return err
	}
	if cpu > limits.MaxEnvCPUMilli {
		return quotaErr(fmt.Sprintf("单环境 CPU 不能超过平台单环境上限 %g 核", float64(limits.MaxEnvCPUMilli)/1000))
	}
	if mem > limits.MaxEnvMemMi {
		return quotaErr(fmt.Sprintf("单环境内存不能超过平台单环境上限 %g GiB", float64(limits.MaxEnvMemMi)/1024))
	}
	old, err := scanEnv(tx.QueryRow(ctx, `SELECT `+envCols+` FROM environments WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return err
	}
	if old.DesiredState != "stopped" {
		return quotaErr("只能在环境停止后编辑")
	}
	if old.RootPV && storage > limits.MaxEnvStorageGi {
		return quotaErr(fmt.Sprintf("单环境存储不能超过平台单环境上限 %d GiB", limits.MaxEnvStorageGi))
	}
	limitCPU, limitMem, limitStorage, err := userLimitsQ(ctx, tx, old.UserID)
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
		otherUser, err := storageByUserExcludingEnvQ(ctx, tx, old.UserID, id)
		if err != nil {
			return err
		}
		if otherUser+storage > limitStorage {
			return quotaErr("全部环境的存储总量将超出所属用户的个人存储上限")
		}
	}
	if err := validateSharedStorageForEnvTx(ctx, tx, sharedStorageID, old.UserID); err != nil {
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
	if _, err := tx.Exec(ctx, `UPDATE environments SET storage_gi=$2,updated_at=now() WHERE id=$1 AND storage_gi=$3`, envID, oldStorage, newStorage); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveSharedStorage 在团队锁事务内校验个人/团队共享存储配额并写入预留记录。
func (d *DB) ReserveSharedStorage(ctx context.Context, s *models.SharedStorage) (*models.SharedStorage, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	if s.Scope == "" {
		s.Scope = "personal"
	}
	switch s.Scope {
	case "public":
		var usersStorage, publicOther int64
		if err := tx.QueryRow(ctx, `SELECT
			COALESCE((SELECT SUM(storage_gi) FROM users),0),
			COALESCE((SELECT SUM(size_gi) FROM shared_storages WHERE scope='public'),0)`).Scan(&usersStorage, &publicOther); err != nil {
			return nil, err
		}
		if usersStorage+publicOther+s.SizeGi > limits.StorageGi {
			return nil, quotaErr("公共共享存储容量将超出平台存储上限")
		}
	case "personal":
		var quota int64
		if err := tx.QueryRow(ctx, `SELECT storage_gi FROM users WHERE id=$1 FOR UPDATE`, s.UserID).Scan(&quota); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, quotaErr("用户不存在")
			}
			return nil, err
		}
		if quota <= 0 {
			return nil, quotaErr("管理员尚未为您分配存储额度")
		}
		userUsage, err := usageByUserQ(ctx, tx, s.UserID)
		if err != nil {
			return nil, err
		}
		if userUsage.StorageGi+s.SizeGi > quota {
			return nil, quotaErr("共享存储容量将超出您的个人存储上限")
		}
	default:
		return nil, quotaErr("不支持的共享存储类型")
	}
	rec, err := scanSharedStorage(tx.QueryRow(ctx, `INSERT INTO shared_storages (user_id,name,pvc_name,namespace,size_gi,scope)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+sharedStorageCols,
		s.UserID, s.Name, s.PVCName, s.Namespace, s.SizeGi, s.Scope))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rec, nil
}

// ReserveSharedStorageSize 在团队锁事务内校验扩容增量并先写入预留容量。
func (d *DB) ReserveSharedStorageSize(ctx context.Context, id, newSize int64) (*models.SharedStorage, int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, 0, err
	}
	rec, err := scanSharedStorage(tx.QueryRow(ctx, `SELECT `+sharedStorageCols+` FROM shared_storages WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, 0, err
	}
	if newSize <= rec.SizeGi {
		return nil, 0, quotaErr("共享存储只能扩容，不能缩小或保持不变")
	}
	oldSize := rec.SizeGi
	switch rec.Scope {
	case "public":
		var usersStorage, publicOther int64
		if err := tx.QueryRow(ctx, `SELECT
			COALESCE((SELECT SUM(storage_gi) FROM users),0),
			COALESCE((SELECT SUM(size_gi) FROM shared_storages WHERE scope='public' AND id<>$1),0)`, id).Scan(&usersStorage, &publicOther); err != nil {
			return nil, 0, err
		}
		if usersStorage+publicOther+newSize > limits.StorageGi {
			return nil, 0, quotaErr("扩容后将超出平台存储上限")
		}
	case "personal":
		var quota int64
		if err := tx.QueryRow(ctx, `SELECT storage_gi FROM users WHERE id=$1 FOR UPDATE`, rec.UserID).Scan(&quota); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, 0, quotaErr("用户不存在")
			}
			return nil, 0, err
		}
		usage, err := usageByUserQ(ctx, tx, rec.UserID)
		if err != nil {
			return nil, 0, err
		}
		if usage.StorageGi-rec.SizeGi+newSize > quota {
			return nil, 0, quotaErr("扩容后将超出您的个人存储上限")
		}
	default:
		return nil, 0, quotaErr("不支持的共享存储类型")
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

// ReserveEnvPort 在团队/环境锁事务内校验自定义端口数量上限并预留记录。
func (d *DB) ReserveEnvPort(ctx context.Context, envID int64, containerPort int32, svcName, protocol string, max int) (*models.EnvPort, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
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

// DeleteEnvPortReserved 在团队/环境锁事务内删除端口预留记录（失败回滚使用）。
func (d *DB) DeleteEnvPortReserved(ctx context.Context, envID, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM env_ports WHERE env_id=$1 AND id=$2`, envID, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateUserAndRolesReserved 锁定用户涉及的团队后同步平台角色变更，防并发降级导致团队无管理员。
func (d *DB) ReserveCreateUser(ctx context.Context, username, password, displayName, email, phone, oauthSub string, isAdmin bool, cpu, mem, storage int64) (*models.User, error) {
	if cpu < 0 || mem < 0 || storage < 0 {
		return nil, quotaErr("资源配额不能为负数")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	allocCPU, allocMem, allocStorage, err := platformAllocatedQ(ctx, tx)
	if err != nil {
		return nil, err
	}
	if allocCPU+cpu > limits.CPUMilli || allocMem+mem > limits.MemMi || allocStorage+storage > limits.StorageGi {
		return nil, quotaErr("用户配额总量将超出平台总资源上限")
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO users (username,password_hash,display_name,email,phone,oauth_sub,is_platform_admin,cpu_milli,mem_mi,storage_gi)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		username, string(hash), displayName, email, phone, oauthSub, isAdmin, cpu, mem, storage).Scan(&id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d.GetUserByID(ctx, id)
}

func (d *DB) ReserveUpdateUser(ctx context.Context, id int64, displayName, email, phone string, isAdmin, disabled bool, password string, cpu, mem, storage int64) error {
	if cpu < 0 || mem < 0 || storage < 0 {
		return quotaErr("资源配额不能为负数")
	}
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
	limits, err := lockPlatformLimitsTx(ctx, tx)
	if err != nil {
		return err
	}
	var oldCPU, oldMem, oldStorage int64
	var oldAdmin bool
	if err := tx.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi,is_platform_admin FROM users WHERE id=$1 FOR UPDATE`, id).
		Scan(&oldCPU, &oldMem, &oldStorage, &oldAdmin); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if oldAdmin && (!isAdmin || disabled) {
		var admins int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE is_platform_admin AND NOT disabled AND id<>$1`, id).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return conflictErr("平台至少需要保留一名系统管理员")
		}
	}
	usage, err := usageByUserQ(ctx, tx, id)
	if err != nil {
		return err
	}
	if cpu < usage.CPUMilli || mem < usage.MemMi || storage < usage.StorageGi {
		return quotaErr(fmt.Sprintf("资源配额不能低于当前已用量（CPU 运行中 %d m / 内存 %d Mi / 存储 %d Gi）", usage.CPUMilli, usage.MemMi, usage.StorageGi))
	}
	allocCPU, allocMem, allocStorage, err := platformAllocatedQ(ctx, tx)
	if err != nil {
		return err
	}
	if allocCPU-oldCPU+cpu > limits.CPUMilli || allocMem-oldMem+mem > limits.MemMi || allocStorage-oldStorage+storage > limits.StorageGi {
		return quotaErr("用户配额总量将超出平台总资源上限")
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET
		display_name=$2, email=$3, phone=$4, is_platform_admin=$5, disabled=$6,
		cpu_milli=$7, mem_mi=$8, storage_gi=$9,
		password_hash=COALESCE($10, password_hash) WHERE id=$1`,
		id, displayName, email, phone, isAdmin, disabled, cpu, mem, storage, pw); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateOAuthProfile 在 OAuth 登录成功后同步外部资料，不触碰角色、配额、密码与禁用状态。
func (d *DB) UpdateOAuthProfile(ctx context.Context, id int64, displayName, email, phone, oauthSub string) error {
	_, err := d.pool.Exec(ctx, `UPDATE users SET
		display_name=CASE WHEN $2<>'' THEN $2 ELSE display_name END,
		email=CASE WHEN $3<>'' THEN $3 ELSE email END,
		phone=CASE WHEN $4<>'' THEN $4 ELSE phone END,
		oauth_sub=CASE WHEN $5<>'' THEN $5 ELSE oauth_sub END
		WHERE id=$1`, id, displayName, email, phone, oauthSub)
	return err
}

// RenameOAuthUser 把按 sub 自动生成的占位用户名（edu_<sub>）更正为头歌 login，并同步资料。
func (d *DB) RenameOAuthUser(ctx context.Context, id int64, username, displayName, email, phone, oauthSub string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var exists int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE username=$1 AND id<>$2`, username, id).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return conflictErr("用户名已被占用")
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET username=$2,
		display_name=CASE WHEN $3<>'' THEN $3 ELSE display_name END,
		email=CASE WHEN $4<>'' THEN $4 ELSE email END,
		phone=CASE WHEN $5<>'' THEN $5 ELSE phone END,
		oauth_sub=CASE WHEN $6<>'' THEN $6 ELSE oauth_sub END
		WHERE id=$1`, id, username, displayName, email, phone, oauthSub); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) DeleteUserReserved(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := lockPlatformLimitsTx(ctx, tx); err != nil {
		return err
	}
	var isAdmin bool
	if err := tx.QueryRow(ctx, `SELECT is_platform_admin FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&isAdmin); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if isAdmin {
		var admins int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE is_platform_admin AND NOT disabled AND id<>$1`, id).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return conflictErr("平台至少需要保留一名系统管理员")
		}
	}
	var envCount, storageCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE user_id=$1`, id).Scan(&envCount); err != nil {
		return err
	}
	if envCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有 %d 个科研环境，请先删除后再删除用户", envCount))
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE user_id=$1`, id).Scan(&storageCount); err != nil {
		return err
	}
	if storageCount > 0 {
		return conflictErr(fmt.Sprintf("该用户仍有 %d 个共享存储，请先删除后再删除用户", storageCount))
	}
	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) RollbackSharedStorageSize(ctx context.Context, id, oldSize, newSize int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE shared_storages SET size_gi=$2 WHERE id=$1 AND size_gi=$3`, id, oldSize, newSize); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteSharedStorageReserved 在团队锁事务中重新校验挂载引用后删除共享存储并释放配额。
func (d *DB) DeleteSharedStorageReserved(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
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
