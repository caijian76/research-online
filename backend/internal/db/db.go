package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"research-platform/backend/internal/models"
)

type DB struct {
	pool *pgxpool.Pool
}

var ErrNotFound = errors.New("not found")
var ErrSnapshotLimit = errors.New("snapshot limit reached")
var ErrCategoryCodeTaken = errors.New("category code already taken")
var ErrCategoryOrder = errors.New("category order list is incomplete or invalid")

const SnapshotLimitPerEnv = 5

func Open(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

func (d *DB) Close() { d.pool.Close() }

func (d *DB) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id BIGSERIAL PRIMARY KEY,
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	is_platform_admin BOOLEAN NOT NULL DEFAULT FALSE,
	disabled BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS units (
	id BIGSERIAL PRIMARY KEY,
	name TEXT NOT NULL,
	slug TEXT UNIQUE NOT NULL,
	namespace TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	cpu_milli BIGINT NOT NULL DEFAULT 0,
	mem_mi BIGINT NOT NULL DEFAULT 0,
	storage_gi BIGINT NOT NULL DEFAULT 0,
	disabled BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS memberships (
	id BIGSERIAL PRIMARY KEY,
	unit_id BIGINT NOT NULL REFERENCES units(id) ON DELETE CASCADE,
	user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	role TEXT NOT NULL DEFAULT 'member',
	cpu_milli BIGINT NOT NULL DEFAULT 0,
	mem_mi BIGINT NOT NULL DEFAULT 0,
	storage_gi BIGINT NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	UNIQUE(unit_id, user_id)
);
CREATE TABLE IF NOT EXISTS template_categories (
	id BIGSERIAL PRIMARY KEY,
	code TEXT UNIQUE NOT NULL,
	name TEXT NOT NULL,
	sort INT NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS templates (
	id BIGSERIAL PRIMARY KEY,
	category_id BIGINT NOT NULL REFERENCES template_categories(id),
	name TEXT UNIQUE NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	image TEXT NOT NULL,
	rootpv BOOLEAN NOT NULL DEFAULT TRUE,
	ephemeral BOOLEAN NOT NULL DEFAULT FALSE,
	cpu_milli BIGINT NOT NULL,
	mem_mi BIGINT NOT NULL,
	storage_gi BIGINT NOT NULL,
	ssh_port INT NOT NULL DEFAULT 22,
	vnc_port INT NOT NULL DEFAULT 6080,
	coder_port INT NOT NULL DEFAULT 6063,
	jupyter_port INT NOT NULL DEFAULT 8888,
	graphical BOOLEAN NOT NULL DEFAULT TRUE,
	coder_enabled BOOLEAN NOT NULL DEFAULT TRUE,
	jupyter_enabled BOOLEAN NOT NULL DEFAULT TRUE,
	enabled BOOLEAN NOT NULL DEFAULT TRUE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS template_services (
	id BIGSERIAL PRIMARY KEY,
	template_id BIGINT NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	port INT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_template_service_tpl ON template_services(template_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_template_service_name ON template_services(template_id, lower(name));
CREATE TABLE IF NOT EXISTS environments (
	id BIGSERIAL PRIMARY KEY,
	name TEXT NOT NULL,
	unit_id BIGINT NOT NULL REFERENCES units(id) ON DELETE CASCADE,
	user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	template_id BIGINT NOT NULL DEFAULT 0,
	namespace TEXT NOT NULL,
	pod_name TEXT NOT NULL,
	pvc_name TEXT NOT NULL DEFAULT '',
	ssh_service TEXT NOT NULL DEFAULT '',
	vnc_service TEXT NOT NULL DEFAULT '',
	coder_service TEXT NOT NULL DEFAULT '',
	jupyter_service TEXT NOT NULL DEFAULT '',
	image TEXT NOT NULL DEFAULT '',
	image_pinned TEXT NOT NULL DEFAULT '',
	cpu_milli BIGINT NOT NULL,
	mem_mi BIGINT NOT NULL,
	storage_gi BIGINT NOT NULL DEFAULT 0,
	rootpv BOOLEAN NOT NULL DEFAULT TRUE,
	graphical BOOLEAN NOT NULL DEFAULT TRUE,
	coder_enabled BOOLEAN NOT NULL DEFAULT FALSE,
	jupyter_enabled BOOLEAN NOT NULL DEFAULT FALSE,
	template_graphical BOOLEAN,
	template_coder_enabled BOOLEAN,
	template_jupyter_enabled BOOLEAN,
	shm_enabled BOOLEAN NOT NULL DEFAULT FALSE,
	shm_mi BIGINT NOT NULL DEFAULT 0,
	ssh_port INT NOT NULL DEFAULT 22,
	vnc_port INT NOT NULL DEFAULT 6080,
	coder_port INT NOT NULL DEFAULT 0,
	jupyter_port INT NOT NULL DEFAULT 0,
	node_port_ssh INT NOT NULL DEFAULT 0,
	node_port_vnc INT NOT NULL DEFAULT 0,
	node_port_coder INT NOT NULL DEFAULT 0,
	node_port_jupyter INT NOT NULL DEFAULT 0,
	ssh_user TEXT NOT NULL DEFAULT 'root',
	ssh_password_enc TEXT NOT NULL DEFAULT '',
	vnc_password_enc TEXT NOT NULL DEFAULT '',
	coder_password_enc TEXT NOT NULL DEFAULT '',
	jupyter_password_enc TEXT NOT NULL DEFAULT '',
	desired_state TEXT NOT NULL DEFAULT 'running',
	status TEXT NOT NULL DEFAULT 'creating',
	status_message TEXT NOT NULL DEFAULT '',
	operation TEXT NOT NULL DEFAULT '',
	operation_token TEXT NOT NULL DEFAULT '',
	operation_started_at TIMESTAMPTZ,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_env_unit ON environments(unit_id);
CREATE INDEX IF NOT EXISTS idx_env_user ON environments(user_id);
-- 主机名即 Pod 名称，同一命名空间（研发团队）内不允许重名
CREATE UNIQUE INDEX IF NOT EXISTS idx_env_pod_name ON environments(namespace, pod_name);
CREATE TABLE IF NOT EXISTS env_ports (
	id BIGSERIAL PRIMARY KEY,
	env_id BIGINT NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
	container_port INT NOT NULL,
	node_port INT NOT NULL DEFAULT 0,
	service_name TEXT NOT NULL DEFAULT '',
	protocol TEXT NOT NULL DEFAULT 'TCP',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_env_port_env ON env_ports(env_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_env_port_unique ON env_ports(env_id, container_port, protocol);
CREATE TABLE IF NOT EXISTS env_services (
	id BIGSERIAL PRIMARY KEY,
	env_id BIGINT NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	port INT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	enabled BOOLEAN NOT NULL DEFAULT TRUE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_env_service_env ON env_services(env_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_env_service_name ON env_services(env_id, lower(name));
CREATE TABLE IF NOT EXISTS shared_storages (
	id BIGSERIAL PRIMARY KEY,
	user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	unit_id BIGINT NOT NULL REFERENCES units(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	pvc_name TEXT NOT NULL,
	namespace TEXT NOT NULL,
	size_gi BIGINT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'personal',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_shared_storage_unit ON shared_storages(unit_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_shared_storage_pvc ON shared_storages(namespace, pvc_name);
CREATE TABLE IF NOT EXISTS snapshots (
	id BIGSERIAL PRIMARY KEY,
	env_id BIGINT NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	k8s_name TEXT UNIQUE NOT NULL,
	status TEXT NOT NULL DEFAULT 'creating',
	size_bytes BIGINT NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_snapshot_env ON snapshots(env_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_snapshot_env_name ON snapshots(env_id, lower(name));
CREATE TABLE IF NOT EXISTS custom_images (
	id BIGSERIAL PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	repository TEXT NOT NULL,
	tag TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'queued',
	base_image_ref TEXT NOT NULL DEFAULT '',
	base_image_digest TEXT NOT NULL DEFAULT '',
	architecture TEXT NOT NULL DEFAULT '',
	manifest_digest TEXT NOT NULL DEFAULT '',
	config_digest TEXT NOT NULL DEFAULT '',
	layer_digest TEXT NOT NULL DEFAULT '',
	compressed_size BIGINT NOT NULL DEFAULT 0,
	uncompressed_size BIGINT NOT NULL DEFAULT 0,
	source_snapshot_id BIGINT NOT NULL DEFAULT 0,
	source_snapshot_name TEXT NOT NULL DEFAULT '',
	source_env_id BIGINT NOT NULL DEFAULT 0,
	source_env_name TEXT NOT NULL DEFAULT '',
	source_env_namespace TEXT NOT NULL DEFAULT '',
	source_env_pod_name TEXT NOT NULL DEFAULT '',
	source_template_id BIGINT NOT NULL DEFAULT 0,
	source_template_name TEXT NOT NULL DEFAULT '',
	owner_unit_id BIGINT,
	created_by BIGINT NOT NULL DEFAULT 0,
	created_by_name TEXT NOT NULL DEFAULT '',
	build_job_namespace TEXT NOT NULL DEFAULT '',
	build_job_name TEXT NOT NULL DEFAULT '',
	build_pvc_name TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	started_at TIMESTAMPTZ,
	finished_at TIMESTAMPTZ,
	retired_at TIMESTAMPTZ,
	retired_by BIGINT NOT NULL DEFAULT 0,
	retired_by_name TEXT NOT NULL DEFAULT '',
	purged_at TIMESTAMPTZ,
	purged_by BIGINT NOT NULL DEFAULT 0,
	purged_by_name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_custom_image_owner_unit ON custom_images(owner_unit_id);
CREATE INDEX IF NOT EXISTS idx_custom_image_status ON custom_images(status);
CREATE INDEX IF NOT EXISTS idx_custom_image_source_snapshot ON custom_images(source_snapshot_id);
CREATE TABLE IF NOT EXISTS image_tags (
	repository TEXT NOT NULL,
	tag TEXT NOT NULL,
	custom_image_id BIGINT NOT NULL REFERENCES custom_images(id),
	state TEXT NOT NULL DEFAULT 'reserved',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (repository, tag)
);
CREATE INDEX IF NOT EXISTS idx_image_tag_custom_image ON image_tags(custom_image_id);
CREATE TABLE IF NOT EXISTS settings (
	id INT PRIMARY KEY DEFAULT 1,
	cpu_milli BIGINT NOT NULL DEFAULT 0,
	mem_mi BIGINT NOT NULL DEFAULT 0,
	storage_gi BIGINT NOT NULL DEFAULT 0,
	ephemeral_storage_mi BIGINT NOT NULL DEFAULT 500,
	allow_ephemeral BOOLEAN NOT NULL DEFAULT TRUE
);
INSERT INTO settings (id) VALUES (1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS audit_logs (
	id BIGSERIAL PRIMARY KEY,
	user_id BIGINT NOT NULL DEFAULT 0,
	username TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
`

func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.pool.Exec(ctx, schema); err != nil {
		return err
	}
	migrations := []string{
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS ephemeral BOOLEAN NOT NULL DEFAULT FALSE`,
		`UPDATE templates SET ephemeral=TRUE WHERE rootpv=FALSE`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS coder_port INT NOT NULL DEFAULT 6063`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS jupyter_port INT NOT NULL DEFAULT 8888`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS graphical BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS coder_enabled BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS jupyter_enabled BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS graphical BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shm_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shm_mi BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS coder_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS jupyter_enabled BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS coder_service TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS jupyter_service TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS coder_port INT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS jupyter_port INT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS node_port_coder INT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS node_port_jupyter INT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS coder_password_enc TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS jupyter_password_enc TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE template_services ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE env_services ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE env_services ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS template_graphical BOOLEAN`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS template_coder_enabled BOOLEAN`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS template_jupyter_enabled BOOLEAN`,
		`UPDATE environments e SET template_graphical=t.graphical, template_coder_enabled=t.coder_enabled, template_jupyter_enabled=t.jupyter_enabled FROM templates t WHERE e.template_id=t.id AND (e.template_graphical IS NULL OR e.template_coder_enabled IS NULL OR e.template_jupyter_enabled IS NULL)`,
		`INSERT INTO template_categories (code,name,sort) VALUES ('os','操作系统',10),('dev','开发环境',15),('database','数据库',20) ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, sort=EXCLUDED.sort`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS category_id BIGINT`,
		`UPDATE templates SET category_id=(SELECT id FROM template_categories WHERE code='os') WHERE category_id IS NULL`,
		`ALTER TABLE templates ALTER COLUMN category_id SET NOT NULL`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='templates_category_id_fkey') THEN ALTER TABLE templates ADD CONSTRAINT templates_category_id_fkey FOREIGN KEY (category_id) REFERENCES template_categories(id) ON DELETE RESTRICT; END IF; END $$`,
		`ALTER TABLE settings ADD COLUMN IF NOT EXISTS ephemeral_storage_mi BIGINT NOT NULL DEFAULT 500`,
		`ALTER TABLE settings ADD COLUMN IF NOT EXISTS allow_ephemeral BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS image_pinned TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS operation TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS operation_token TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS operation_started_at TIMESTAMPTZ`,
		`ALTER TABLE shared_storages ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'personal'`,
		`DROP INDEX IF EXISTS idx_shared_storage_user_name`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_shared_storage_user_name ON shared_storages(user_id, lower(name)) WHERE scope='personal'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_shared_storage_unit_name ON shared_storages(unit_id, lower(name)) WHERE scope='unit'`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shared_storage_id BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shared_pvc_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shared_mount_path TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS shared_read_only BOOLEAN NOT NULL DEFAULT TRUE`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS custom_image_id BIGINT`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS custom_image_id BIGINT`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='templates_custom_image_id_fkey') THEN ALTER TABLE templates ADD CONSTRAINT templates_custom_image_id_fkey FOREIGN KEY (custom_image_id) REFERENCES custom_images(id) ON DELETE RESTRICT; END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='environments_custom_image_id_fkey') THEN ALTER TABLE environments ADD CONSTRAINT environments_custom_image_id_fkey FOREIGN KEY (custom_image_id) REFERENCES custom_images(id) ON DELETE RESTRICT; END IF; END $$`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS image_display TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE environments ADD COLUMN IF NOT EXISTS image_display TEXT NOT NULL DEFAULT ''`,
		`UPDATE templates t SET image_display = ci.repository || ':' || ci.tag FROM custom_images ci WHERE t.custom_image_id = ci.id AND t.image_display = ''`,
		`UPDATE templates SET image_display = image WHERE image_display = ''`,
		`UPDATE environments e SET image_display = ci.repository || ':' || ci.tag FROM custom_images ci WHERE e.custom_image_id = ci.id AND e.image_display = ''`,
		`UPDATE environments SET image_display = image WHERE image_display = ''`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'platform'`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS unit_id BIGINT`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE templates ADD COLUMN IF NOT EXISTS created_by_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE templates DROP CONSTRAINT IF EXISTS templates_name_key`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='templates_scope_unit_check') THEN ALTER TABLE templates ADD CONSTRAINT templates_scope_unit_check CHECK ((scope='platform' AND unit_id IS NULL) OR (scope='unit' AND unit_id IS NOT NULL)); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='templates_unit_id_fkey') THEN ALTER TABLE templates ADD CONSTRAINT templates_unit_id_fkey FOREIGN KEY (unit_id) REFERENCES units(id) ON DELETE RESTRICT; END IF; END $$`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_templates_platform_name ON templates (lower(name)) WHERE scope='platform'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_templates_unit_name ON templates (unit_id, lower(name)) WHERE scope='unit'`,
	}
	for _, q := range migrations {
		if _, err := d.pool.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) Seed(ctx context.Context, adminUser, adminPass string) error {
	var count int
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte(adminPass), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if _, err := d.pool.Exec(ctx,
			`INSERT INTO users (username, password_hash, display_name, is_platform_admin) VALUES ($1,$2,$3,TRUE)`,
			adminUser, string(hash), "平台管理员"); err != nil {
			return err
		}
	}
	if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM templates`).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	insertTemplate := `INSERT INTO templates
		(category_id, name, description, image, image_display, rootpv, ephemeral, cpu_milli, mem_mi, storage_gi, ssh_port, vnc_port, coder_port, jupyter_port, graphical, coder_enabled, jupyter_enabled, enabled)
		VALUES ((SELECT id FROM template_categories WHERE code=$1),$2,$3,$4,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`

	osTemplates := []struct {
		name, description, image string
		storageGi                int64
	}{
		{
			name: "Ubuntu 24 一体化系统",
			description: "支持持久化或临时模式的 Ubuntu 24 桌面环境\n" +
				"1.Xfce4 中文桌面环境，支持 TigerVNC 远程桌面 ,noVNC支持\n" +
				"2.Firefox 浏览器\n" +
				"3.支持中文输入法\n" +
				"4.Python 3.12 UV环境\n" +
				"5.OpenJDK 21 headless 环境\n" +
				"6.Nodejs 24.x\n" +
				"7.C C++ 13 环境\n" +
				"8.code server环境",
			image:     "registry.cn-hangzhou.aliyuncs.com/jackc/ubuntu-24-allinone:v0.4.3",
			storageGi: 1,
		},
		{
			name: "CentOS 9 一体化系统",
			description: "Centos9 All IN ONE\n" +
				"XFCE4 桌面环境，支持 TigerVNC 远程桌面 ,noVNC支持\n" +
				"Firefox 浏览器\n" +
				"支持中文输入法\n" +
				"支持 root 登录 ssh\n" +
				"Python 3.9 UV环境\n" +
				"JupyterLab 环境\n" +
				"JupyterNote 环境\n" +
				"Code-Server(CodeRaft) 环境 环境，部署中文支持、Python插件、C/C++插件、Java插件\n" +
				"OpenJDK 11\n" +
				"Nodejs 22.x\n" +
				"C C++ 11 环境",
			image:     "registry.cn-hangzhou.aliyuncs.com/jackc/centos-9-allinone:v0.2.1",
			storageGi: 2,
		},
	}
	for _, t := range osTemplates {
		if _, err := tx.Exec(ctx, insertTemplate, "os", t.name, t.description, t.image, true, true, 2000, 2048, t.storageGi, 22, 6901, 6063, 8888, true, true, true, true); err != nil {
			return err
		}
	}

	var dbTemplateID int64
	if err := tx.QueryRow(ctx, insertTemplate+" RETURNING id", "database",
		"一体化关系型数据库",
		"多款关系型数据库支持\n-----------------\nMariadb 10.11 数据库\nPostgreSql 16 数据库\n",
		"registry.cn-hangzhou.aliyuncs.com/jackc/database-aio:v0.0.5",
		true, true, 2000, 2048, 5, 22, 6901, 6063, 8888, false, true, false, true).Scan(&dbTemplateID); err != nil {
		return err
	}
	dbServices := []struct {
		name        string
		port        int32
		description string
	}{
		{"mariadb", 3036, "用户root，初始密码changeme"},
		{"postgresql", 5432, "用户postgres，初始密码changeme"},
	}
	for _, svc := range dbServices {
		if _, err := tx.Exec(ctx, `INSERT INTO template_services (template_id,name,port,description) VALUES ($1,$2,$3,$4)`,
			dbTemplateID, svc.name, svc.port, svc.description); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ---------- users ----------

const userCols = `id, username, password_hash, display_name, email, is_platform_admin, disabled, created_at`

func scanUser(row pgx.Row) (*models.User, error) {
	var u models.User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Email, &u.IsPlatformAdmin, &u.Disabled, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (d *DB) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	return scanUser(d.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE username=$1`, username))
}

func (d *DB) GetUserByID(ctx context.Context, id int64) (*models.User, error) {
	return scanUser(d.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id))
}

func (d *DB) ListUsers(ctx context.Context) ([]models.User, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT u.id, u.username, u.password_hash, u.display_name, u.email,
		       u.is_platform_admin, u.disabled, u.created_at,
		       COALESCE(bool_or(m.role = 'unit_admin'), false),
		       COALESCE(string_agg(DISTINCT un.name, '、'), '')
		FROM users u
		LEFT JOIN memberships m ON m.user_id = u.id
		LEFT JOIN units un ON un.id = m.unit_id
		GROUP BY u.id
		ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.User{}
	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Email, &u.IsPlatformAdmin, &u.Disabled, &u.CreatedAt, &u.IsUnitAdmin, &u.UnitNames); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *DB) CreateUser(ctx context.Context, username, password, displayName, email string, isAdmin bool) (*models.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return scanUser(d.pool.QueryRow(ctx, `INSERT INTO users (username,password_hash,display_name,email,is_platform_admin)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+userCols, username, string(hash), displayName, email, isAdmin))
}

func (d *DB) CreateUserWithMembership(ctx context.Context, username, password, displayName, email string, isAdmin bool, role string, unitID int64) (*models.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	user, err := scanUser(tx.QueryRow(ctx, `INSERT INTO users (username,password_hash,display_name,email,is_platform_admin)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+userCols, username, string(hash), displayName, email, isAdmin))
	if err != nil {
		return nil, err
	}
	if unitID > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (unit_id,user_id,role,cpu_milli,mem_mi,storage_gi)
			VALUES ($1,$2,$3,0,0,0)`, unitID, user.ID, role); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return user, nil
}

func (d *DB) UpdateUser(ctx context.Context, id int64, displayName, email string, isAdmin, disabled bool, password string) error {
	var pw any
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		pw = string(hash)
	}
	_, err := d.pool.Exec(ctx, `UPDATE users SET
		display_name=$2, email=$3, is_platform_admin=$4, disabled=$5,
		password_hash=COALESCE($6, password_hash) WHERE id=$1`,
		id, displayName, email, isAdmin, disabled, pw)
	return err
}

func (d *DB) UpdateUserAndRoles(ctx context.Context, id int64, displayName, email string, isAdmin, disabled bool, password, role string, syncRole bool) error {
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

func (d *DB) ChangePassword(ctx context.Context, id int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = d.pool.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, id, string(hash))
	return err
}

func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (d *DB) CountPlatformAdmins(ctx context.Context) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE is_platform_admin`).Scan(&n)
	return n, err
}

func (d *DB) DeleteUser(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	return err
}

// ---------- units ----------

const unitCols = `id, name, slug, namespace, description, cpu_milli, mem_mi, storage_gi, disabled, created_at`

func scanUnit(row pgx.Row) (*models.Unit, error) {
	var u models.Unit
	err := row.Scan(&u.ID, &u.Name, &u.Slug, &u.Namespace, &u.Description, &u.CPUMilli, &u.MemMi, &u.StorageGi, &u.Disabled, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (d *DB) CreateUnit(ctx context.Context, name, slug, ns, desc string, cpu, mem, storage int64) (*models.Unit, error) {
	return scanUnit(d.pool.QueryRow(ctx, `INSERT INTO units (name,slug,namespace,description,cpu_milli,mem_mi,storage_gi)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+unitCols, name, slug, ns, desc, cpu, mem, storage))
}

func (d *DB) GetUnit(ctx context.Context, id int64) (*models.Unit, error) {
	return scanUnit(d.pool.QueryRow(ctx, `SELECT `+unitCols+` FROM units WHERE id=$1`, id))
}

func (d *DB) GetUnitBySlug(ctx context.Context, slug string) (*models.Unit, error) {
	return scanUnit(d.pool.QueryRow(ctx, `SELECT `+unitCols+` FROM units WHERE slug=$1`, slug))
}

func (d *DB) ListUnits(ctx context.Context) ([]models.UnitView, error) {
	rows, err := d.pool.Query(ctx, `SELECT u.id,u.name,u.slug,u.namespace,u.description,u.cpu_milli,u.mem_mi,u.storage_gi,u.disabled,u.created_at,
		(SELECT count(*) FROM memberships m WHERE m.unit_id=u.id),
		(SELECT count(*) FROM environments e WHERE e.unit_id=u.id),
		COALESCE((SELECT sum(e.cpu_milli) FROM environments e WHERE e.unit_id=u.id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.mem_mi) FROM environments e WHERE e.unit_id=u.id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.storage_gi) FROM environments e WHERE e.unit_id=u.id),0)
			+COALESCE((SELECT sum(s.size_gi) FROM shared_storages s WHERE s.unit_id=u.id),0),
		COALESCE((SELECT sum(m.storage_gi) FROM memberships m WHERE m.unit_id=u.id),0)
			+COALESCE((SELECT sum(s.size_gi) FROM shared_storages s WHERE s.unit_id=u.id AND s.scope='unit'),0)
		FROM units u ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.UnitView{}
	for rows.Next() {
		var v models.UnitView
		if err := rows.Scan(&v.ID, &v.Name, &v.Slug, &v.Namespace, &v.Description, &v.CPUMilli, &v.MemMi, &v.StorageGi, &v.Disabled, &v.CreatedAt,
			&v.MemberCount, &v.EnvCount, &v.UsedCPUMilli, &v.UsedMemMi, &v.UsedStorageGi, &v.AllocatedStorageGi); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *DB) UpdateUnit(ctx context.Context, id int64, name, desc string, cpu, mem, storage int64, disabled bool) error {
	_, err := d.pool.Exec(ctx, `UPDATE units SET name=$2, description=$3, cpu_milli=$4, mem_mi=$5, storage_gi=$6, disabled=$7 WHERE id=$1`,
		id, name, desc, cpu, mem, storage, disabled)
	return err
}

func (d *DB) DeleteUnit(ctx context.Context, id int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE custom_images SET owner_unit_id=NULL WHERE owner_unit_id=$1 AND status='purged'`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM units WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) SumUnitLimits(ctx context.Context) (models.PlatformLimits, error) {
	var l models.PlatformLimits
	err := d.pool.QueryRow(ctx, `SELECT COALESCE(sum(cpu_milli),0),COALESCE(sum(mem_mi),0),COALESCE(sum(storage_gi),0) FROM units`).
		Scan(&l.CPUMilli, &l.MemMi, &l.StorageGi)
	return l, err
}

func (d *DB) CountUnits(ctx context.Context) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM units`).Scan(&n)
	return n, err
}

// ---------- memberships ----------

func (d *DB) ListMembers(ctx context.Context, unitID int64) ([]models.Membership, error) {
	rows, err := d.pool.Query(ctx, `SELECT m.id,m.unit_id,m.user_id,m.role,m.cpu_milli,m.mem_mi,m.storage_gi,m.created_at,
		u.username,u.display_name,u.disabled,
		COALESCE((SELECT sum(e.cpu_milli) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.mem_mi) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.storage_gi) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id),0)
			+COALESCE((SELECT sum(s.size_gi) FROM shared_storages s WHERE s.unit_id=m.unit_id AND s.user_id=m.user_id AND s.scope='personal'),0),
		(SELECT count(*) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id)
		FROM memberships m JOIN users u ON u.id=m.user_id WHERE m.unit_id=$1 ORDER BY m.id`, unitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Membership{}
	for rows.Next() {
		var m models.Membership
		var disabled bool
		if err := rows.Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt,
			&m.Username, &m.DisplayName, &disabled, &m.UsedCPUMilli, &m.UsedMemMi, &m.UsedStorageGi, &m.EnvCount); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) GetMembership(ctx context.Context, unitID, userID int64) (*models.Membership, error) {
	var m models.Membership
	err := d.pool.QueryRow(ctx, `SELECT id,unit_id,user_id,role,cpu_milli,mem_mi,storage_gi,created_at
		FROM memberships WHERE unit_id=$1 AND user_id=$2`, unitID, userID).
		Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (d *DB) SumMemberStorage(ctx context.Context, unitID, excludeUserID int64) (int64, error) {
	var n int64
	err := d.pool.QueryRow(ctx, `SELECT COALESCE(sum(storage_gi),0) FROM memberships
		WHERE unit_id=$1 AND ($2=0 OR user_id<>$2)`, unitID, excludeUserID).Scan(&n)
	return n, err
}

func (d *DB) SumUnitSharedStorage(ctx context.Context, unitID, excludeID int64) (int64, error) {
	var n int64
	err := d.pool.QueryRow(ctx, `SELECT COALESCE(sum(size_gi),0) FROM shared_storages
		WHERE unit_id=$1 AND scope='unit' AND ($2=0 OR id<>$2)`, unitID, excludeID).Scan(&n)
	return n, err
}

func (d *DB) UpsertMember(ctx context.Context, unitID, userID int64, role string, cpu, mem, storage int64) (*models.Membership, error) {
	var m models.Membership
	err := d.pool.QueryRow(ctx, `INSERT INTO memberships (unit_id,user_id,role,cpu_milli,mem_mi,storage_gi)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (unit_id,user_id) DO UPDATE SET role=EXCLUDED.role,cpu_milli=EXCLUDED.cpu_milli,mem_mi=EXCLUDED.mem_mi,storage_gi=EXCLUDED.storage_gi
		RETURNING id,unit_id,user_id,role,cpu_milli,mem_mi,storage_gi,created_at`,
		unitID, userID, role, cpu, mem, storage).
		Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt)
	return &m, err
}

func (d *DB) DeleteMember(ctx context.Context, unitID, userID int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM memberships WHERE unit_id=$1 AND user_id=$2`, unitID, userID)
	return err
}

func (d *DB) ListUserMemberships(ctx context.Context, userID int64) ([]models.Membership, error) {
	rows, err := d.pool.Query(ctx, `SELECT m.id,m.unit_id,m.user_id,m.role,m.cpu_milli,m.mem_mi,m.storage_gi,m.created_at,
		un.name,un.slug,
		COALESCE((SELECT sum(e.cpu_milli) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.mem_mi) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id AND e.desired_state='running'),0),
		COALESCE((SELECT sum(e.storage_gi) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id),0)
			+COALESCE((SELECT sum(s.size_gi) FROM shared_storages s WHERE s.unit_id=m.unit_id AND s.user_id=m.user_id AND s.scope='personal'),0),
		(SELECT count(*) FROM environments e WHERE e.unit_id=m.unit_id AND e.user_id=m.user_id)
		FROM memberships m JOIN units un ON un.id=m.unit_id WHERE m.user_id=$1 ORDER BY m.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Membership{}
	for rows.Next() {
		var m models.Membership
		if err := rows.Scan(&m.ID, &m.UnitID, &m.UserID, &m.Role, &m.CPUMilli, &m.MemMi, &m.StorageGi, &m.CreatedAt,
			&m.UnitName, &m.UnitSlug, &m.UsedCPUMilli, &m.UsedMemMi, &m.UsedStorageGi, &m.EnvCount); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------- templates ----------

const tplCols = `t.id,t.category_id,c.code AS category_code,c.name AS category_name,t.name,t.description,t.image,t.image_display,t.rootpv,t.ephemeral,t.cpu_milli,t.mem_mi,t.storage_gi,t.ssh_port,t.vnc_port,t.coder_port,t.jupyter_port,t.graphical,t.coder_enabled,t.jupyter_enabled,t.enabled,t.created_at,t.custom_image_id,COALESCE(ci.name,''),COALESCE(ci.tag,''),COALESCE(ci.status,''),t.scope,t.unit_id,COALESCE(u.name,''),t.created_by_name`
const tplFrom = ` FROM templates t JOIN template_categories c ON c.id=t.category_id LEFT JOIN custom_images ci ON ci.id=t.custom_image_id LEFT JOIN units u ON u.id=t.unit_id`

func scanTemplate(row pgx.Row) (*models.Template, error) {
	var t models.Template
	err := row.Scan(&t.ID, &t.CategoryID, &t.CategoryCode, &t.CategoryName, &t.Name, &t.Description, &t.Image, &t.ImageDisplay, &t.RootPV, &t.Ephemeral, &t.CPUMilli, &t.MemMi, &t.StorageGi, &t.SSHPort, &t.VNCPort, &t.CoderPort, &t.JupyterPort, &t.Graphical, &t.CoderEnabled, &t.JupyterEnabled, &t.Enabled, &t.CreatedAt, &t.CustomImageID, &t.CustomImageName, &t.CustomImageTag, &t.CustomImageStatus, &t.Scope, &t.UnitID, &t.UnitName, &t.CreatedByName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (d *DB) listTemplatesWhere(ctx context.Context, where string, args ...any) ([]models.Template, error) {
	q := `SELECT ` + tplCols + tplFrom
	if where != "" {
		q += ` WHERE ` + where
	}
	q += ` ORDER BY c.sort, t.id`
	rows, err := d.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := []models.Template{}
	for rows.Next() {
		var t models.Template
		if err := rows.Scan(&t.ID, &t.CategoryID, &t.CategoryCode, &t.CategoryName, &t.Name, &t.Description, &t.Image, &t.ImageDisplay, &t.RootPV, &t.Ephemeral, &t.CPUMilli, &t.MemMi, &t.StorageGi, &t.SSHPort, &t.VNCPort, &t.CoderPort, &t.JupyterPort, &t.Graphical, &t.CoderEnabled, &t.JupyterEnabled, &t.Enabled, &t.CreatedAt, &t.CustomImageID, &t.CustomImageName, &t.CustomImageTag, &t.CustomImageStatus, &t.Scope, &t.UnitID, &t.UnitName, &t.CreatedByName); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		svcRows, err := d.pool.Query(ctx, `SELECT template_id,id,name,port,description FROM template_services ORDER BY template_id,id`)
		if err != nil {
			return nil, err
		}
		byTpl := map[int64][]models.TemplateService{}
		for svcRows.Next() {
			var tplID int64
			var svc models.TemplateService
			if err := svcRows.Scan(&tplID, &svc.ID, &svc.Name, &svc.Port, &svc.Description); err != nil {
				svcRows.Close()
				return nil, err
			}
			byTpl[tplID] = append(byTpl[tplID], svc)
		}
		svcRows.Close()
		if err := svcRows.Err(); err != nil {
			return nil, err
		}
		for i := range out {
			out[i].Services = byTpl[out[i].ID]
		}
	}
	return out, nil
}

func (d *DB) ListPlatformTemplates(ctx context.Context, includeDisabled bool) ([]models.Template, error) {
	where := "t.scope='platform'"
	if !includeDisabled {
		where += " AND t.enabled=TRUE"
	}
	return d.listTemplatesWhere(ctx, where)
}

func (d *DB) ListUnitTemplates(ctx context.Context, unitID int64, includeDisabled bool) ([]models.Template, error) {
	where := "t.scope='unit' AND t.unit_id=$1"
	if !includeDisabled {
		where += " AND t.enabled=TRUE"
	}
	return d.listTemplatesWhere(ctx, where, unitID)
}

func (d *DB) ListTemplatesForUser(ctx context.Context, platformAdmin bool, unitIDs []int64) ([]models.Template, error) {
	if platformAdmin {
		return d.listTemplatesWhere(ctx, "t.enabled=TRUE")
	}
	if len(unitIDs) == 0 {
		return d.listTemplatesWhere(ctx, "t.enabled=TRUE AND t.scope='platform'")
	}
	return d.listTemplatesWhere(ctx, "t.enabled=TRUE AND (t.scope='platform' OR (t.scope='unit' AND t.unit_id = ANY($1)))", unitIDs)
}

func (d *DB) listTemplateServices(ctx context.Context, templateID int64) ([]models.TemplateService, error) {
	rows, err := d.pool.Query(ctx, `SELECT id,name,port,description FROM template_services WHERE template_id=$1 ORDER BY id`, templateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemplateService{}
	for rows.Next() {
		var s models.TemplateService
		if err := rows.Scan(&s.ID, &s.Name, &s.Port, &s.Description); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) GetTemplate(ctx context.Context, id int64) (*models.Template, error) {
	t, err := scanTemplate(d.pool.QueryRow(ctx, `SELECT `+tplCols+tplFrom+` WHERE t.id=$1`, id))
	if err != nil {
		return nil, err
	}
	if t.Services, err = d.listTemplateServices(ctx, id); err != nil {
		return nil, err
	}
	return t, nil
}

func setTemplateServicesTx(ctx context.Context, tx pgx.Tx, templateID int64, services []models.TemplateService) error {
	if _, err := tx.Exec(ctx, `DELETE FROM template_services WHERE template_id=$1`, templateID); err != nil {
		return err
	}
	for _, s := range services {
		if _, err := tx.Exec(ctx, `INSERT INTO template_services (template_id,name,port,description) VALUES ($1,$2,$3,$4)`,
			templateID, strings.TrimSpace(s.Name), s.Port, strings.TrimSpace(s.Description)); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) ListTemplateCategories(ctx context.Context) ([]models.TemplateCategory, error) {
	rows, err := d.pool.Query(ctx, templateCategorySelect+` ORDER BY c.sort,c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.TemplateCategory{}
	for rows.Next() {
		var c models.TemplateCategory
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.Sort, &c.RefCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const templateCategorySelect = `SELECT c.id,c.code,c.name,c.sort,(SELECT count(*) FROM templates t WHERE t.category_id=c.id) FROM template_categories c`

func (d *DB) GetTemplateCategory(ctx context.Context, id int64) (*models.TemplateCategory, error) {
	var c models.TemplateCategory
	err := d.pool.QueryRow(ctx, templateCategorySelect+` WHERE c.id=$1`, id).Scan(&c.ID, &c.Code, &c.Name, &c.Sort, &c.RefCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) TemplateCategoryNameExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM template_categories WHERE lower(btrim(name))=lower($1))`, name).Scan(&exists)
	return exists, err
}

func (d *DB) CreateTemplateCategory(ctx context.Context, code, name string) (*models.TemplateCategory, error) {
	var id int64
	err := d.pool.QueryRow(ctx, `INSERT INTO template_categories (code,name,sort)
		VALUES ($1,$2,(SELECT COALESCE(MAX(sort),0)+10 FROM template_categories))
		ON CONFLICT (code) DO NOTHING RETURNING id`, code, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCategoryCodeTaken
	}
	if err != nil {
		return nil, err
	}
	return d.GetTemplateCategory(ctx, id)
}

func (d *DB) DeleteTemplateCategory(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM template_categories WHERE id=$1`, id)
	return err
}

// ReorderTemplateCategories 按 ids 给出的先后顺序重写全部类别的 sort（10,20,30...），
// 与 CreateTemplateCategory 取 MAX(sort)+10 的追加逻辑保持一致，避免相邻值撞车。
func (d *DB) ReorderTemplateCategories(ctx context.Context, ids []int64) ([]models.TemplateCategory, error) {
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return nil, ErrCategoryOrder
		}
		seen[id] = true
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM template_categories`).Scan(&total); err != nil {
		return nil, err
	}
	if len(ids) != total {
		return nil, ErrCategoryOrder
	}
	for i, id := range ids {
		tag, err := tx.Exec(ctx, `UPDATE template_categories SET sort=$1 WHERE id=$2`, (i+1)*10, id)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, ErrCategoryOrder
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d.ListTemplateCategories(ctx)
}

func (d *DB) TemplateCategoryExists(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM template_categories WHERE id=$1)`, id).Scan(&exists)
	return exists, err
}

func (d *DB) CreateTemplate(ctx context.Context, t models.Template) (*models.Template, error) {
	if t.Scope == "" {
		t.Scope = "platform"
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO templates (category_id,name,description,image,image_display,rootpv,ephemeral,cpu_milli,mem_mi,storage_gi,ssh_port,vnc_port,coder_port,jupyter_port,graphical,coder_enabled,jupyter_enabled,enabled,custom_image_id,scope,unit_id,created_by,created_by_name)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23) RETURNING id`,
		t.CategoryID, t.Name, t.Description, t.Image, t.ImageDisplay, t.RootPV, t.Ephemeral, t.CPUMilli, t.MemMi, t.StorageGi, t.SSHPort, t.VNCPort, t.CoderPort, t.JupyterPort, t.Graphical, t.CoderEnabled, t.JupyterEnabled, t.Enabled, t.CustomImageID, t.Scope, t.UnitID, t.CreatedBy, t.CreatedByName).Scan(&id)
	if err != nil {
		return nil, err
	}
	if err := setTemplateServicesTx(ctx, tx, id, t.Services); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d.GetTemplate(ctx, id)
}

func (d *DB) UpdateTemplate(ctx context.Context, t models.Template) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE templates SET category_id=$2,name=$3,description=$4,image=$5,image_display=$6,rootpv=$7,ephemeral=$8,cpu_milli=$9,mem_mi=$10,storage_gi=$11,ssh_port=$12,vnc_port=$13,coder_port=$14,jupyter_port=$15,graphical=$16,coder_enabled=$17,jupyter_enabled=$18,enabled=$19,custom_image_id=$20 WHERE id=$1`,
		t.ID, t.CategoryID, t.Name, t.Description, t.Image, t.ImageDisplay, t.RootPV, t.Ephemeral, t.CPUMilli, t.MemMi, t.StorageGi, t.SSHPort, t.VNCPort, t.CoderPort, t.JupyterPort, t.Graphical, t.CoderEnabled, t.JupyterEnabled, t.Enabled, t.CustomImageID); err != nil {
		return err
	}
	if err := setTemplateServicesTx(ctx, tx, t.ID, t.Services); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) DeleteTemplate(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM templates WHERE id=$1`, id)
	return err
}

// ---------- environments ----------

const envCols = `id,name,unit_id,user_id,template_id,namespace,pod_name,pvc_name,ssh_service,vnc_service,coder_service,jupyter_service,image,image_display,image_pinned,custom_image_id,
	cpu_milli,mem_mi,storage_gi,rootpv,graphical,coder_enabled,jupyter_enabled,shm_enabled,shm_mi,ssh_port,vnc_port,coder_port,jupyter_port,node_port_ssh,node_port_vnc,node_port_coder,node_port_jupyter,ssh_user,
	ssh_password_enc,vnc_password_enc,coder_password_enc,jupyter_password_enc,desired_state,status,status_message,created_at,updated_at,template_graphical,template_coder_enabled,template_jupyter_enabled,
	shared_storage_id,shared_pvc_name,shared_mount_path,shared_read_only`

func scanEnv(row pgx.Row) (*models.Environment, error) {
	var e models.Environment
	err := row.Scan(&e.ID, &e.Name, &e.UnitID, &e.UserID, &e.TemplateID, &e.Namespace, &e.PodName, &e.PVCName, &e.SSHService, &e.VNCService, &e.CoderService, &e.JupyterService, &e.Image, &e.ImageDisplay, &e.ImagePinned, &e.CustomImageID,
		&e.CPUMilli, &e.MemMi, &e.StorageGi, &e.RootPV, &e.Graphical, &e.CoderEnabled, &e.JupyterEnabled, &e.ShmEnabled, &e.ShmMi, &e.SSHPort, &e.VNCPort, &e.CoderPort, &e.JupyterPort, &e.NodePortSSH, &e.NodePortVNC, &e.NodePortCoder, &e.NodePortJupyter, &e.SSHUser,
		&e.SSHPasswordEnc, &e.VNCPasswordEnc, &e.CoderPasswordEnc, &e.JupyterPasswordEnc, &e.DesiredState, &e.Status, &e.StatusMessage, &e.CreatedAt, &e.UpdatedAt,
		&e.TemplateGraphical, &e.TemplateCoder, &e.TemplateJupyter,
		&e.SharedStorageID, &e.SharedPVCName, &e.SharedMountPath, &e.SharedReadOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (d *DB) CreateEnvironment(ctx context.Context, e *models.Environment) (*models.Environment, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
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

func (d *DB) GetEnvironment(ctx context.Context, id int64) (*models.Environment, error) {
	e, err := scanEnv(d.pool.QueryRow(ctx, `SELECT `+envCols+` FROM environments WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	if e.Services, err = d.listEnvServices(ctx, id); err != nil {
		return nil, err
	}
	if e.SharedStorageID > 0 {
		var name string
		if err := d.pool.QueryRow(ctx, `SELECT name FROM shared_storages WHERE id=$1`, e.SharedStorageID).Scan(&name); err == nil {
			e.SharedStorageName = name
		}
	}
	return e, nil
}

func (d *DB) listEnvServices(ctx context.Context, envID int64) ([]models.EnvService, error) {
	rows, err := d.pool.Query(ctx, `SELECT id,name,port,description,enabled FROM env_services WHERE env_id=$1 ORDER BY id`, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EnvService{}
	for rows.Next() {
		var s models.EnvService
		if err := rows.Scan(&s.ID, &s.Name, &s.Port, &s.Description, &s.Enabled); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func setEnvServicesTx(ctx context.Context, tx pgx.Tx, envID int64, services []models.EnvService) error {
	if _, err := tx.Exec(ctx, `DELETE FROM env_services WHERE env_id=$1`, envID); err != nil {
		return err
	}
	for _, s := range services {
		if _, err := tx.Exec(ctx, `INSERT INTO env_services (env_id,name,port,description,enabled) VALUES ($1,$2,$3,$4,$5)`,
			envID, strings.TrimSpace(s.Name), s.Port, strings.TrimSpace(s.Description), s.Enabled); err != nil {
			return err
		}
	}
	return nil
}

// EnvironmentExistsByPodName 判断同一命名空间下是否已存在同名主机（Pod 名称）。
func (d *DB) EnvironmentExistsByPodName(ctx context.Context, namespace, podName string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM environments WHERE namespace=$1 AND pod_name=$2)`,
		namespace, podName).Scan(&exists)
	return exists, err
}

func (d *DB) ListEnvironments(ctx context.Context, unitID, userID int64) ([]models.Environment, error) {
	q := `SELECT ` + envCols + ` FROM environments WHERE 1=1`
	args := []any{}
	if unitID > 0 {
		args = append(args, unitID)
		q += fmt.Sprintf(" AND unit_id=$%d", len(args))
	}
	if userID > 0 {
		args = append(args, userID)
		q += fmt.Sprintf(" AND user_id=$%d", len(args))
	}
	q += ` ORDER BY id DESC`
	rows, err := d.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := []models.Environment{}
	for rows.Next() {
		e, err := scanEnv(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		ids := make([]int64, 0, len(out))
		for i := range out {
			ids = append(ids, out[i].ID)
		}
		svcRows, err := d.pool.Query(ctx, `SELECT env_id,id,name,port,description,enabled FROM env_services WHERE env_id = ANY($1) ORDER BY env_id,id`, ids)
		if err != nil {
			return nil, err
		}
		byEnv := map[int64][]models.EnvService{}
		for svcRows.Next() {
			var envID int64
			var s models.EnvService
			if err := svcRows.Scan(&envID, &s.ID, &s.Name, &s.Port, &s.Description, &s.Enabled); err != nil {
				svcRows.Close()
				return nil, err
			}
			byEnv[envID] = append(byEnv[envID], s)
		}
		svcRows.Close()
		if err := svcRows.Err(); err != nil {
			return nil, err
		}
		for i := range out {
			out[i].Services = byEnv[out[i].ID]
		}
	}
	return out, nil
}

func (d *DB) ListEnvironmentsWithNames(ctx context.Context, unitID, userID int64) ([]models.Environment, error) {
	list, err := d.ListEnvironments(ctx, unitID, userID)
	if err != nil || len(list) == 0 {
		return list, err
	}

	unitIDs := map[int64]struct{}{}
	userIDs := map[int64]struct{}{}
	tplIDs := map[int64]struct{}{}
	storageIDs := map[int64]struct{}{}
	for _, e := range list {
		unitIDs[e.UnitID] = struct{}{}
		if e.UserID > 0 {
			userIDs[e.UserID] = struct{}{}
		}
		if e.TemplateID > 0 {
			tplIDs[e.TemplateID] = struct{}{}
		}
		if e.SharedStorageID > 0 {
			storageIDs[e.SharedStorageID] = struct{}{}
		}
	}

	type unitMeta struct{ name, slug string }
	units := map[int64]unitMeta{}
	if ids := keysOf(unitIDs); len(ids) > 0 {
		if rows, err := d.pool.Query(ctx, `SELECT id,name,slug FROM units WHERE id = ANY($1)`, ids); err == nil {
			for rows.Next() {
				var id int64
				var m unitMeta
				if rows.Scan(&id, &m.name, &m.slug) == nil {
					units[id] = m
				}
			}
			rows.Close()
		}
	}

	type userMeta struct{ username, displayName string }
	users := map[int64]userMeta{}
	if ids := keysOf(userIDs); len(ids) > 0 {
		if rows, err := d.pool.Query(ctx, `SELECT id,username,display_name FROM users WHERE id = ANY($1)`, ids); err == nil {
			for rows.Next() {
				var id int64
				var m userMeta
				if rows.Scan(&id, &m.username, &m.displayName) == nil {
					users[id] = m
				}
			}
			rows.Close()
		}
	}

	templates := map[int64]string{}
	if ids := keysOf(tplIDs); len(ids) > 0 {
		if rows, err := d.pool.Query(ctx, `SELECT id,name FROM templates WHERE id = ANY($1)`, ids); err == nil {
			for rows.Next() {
				var id int64
				var name string
				if rows.Scan(&id, &name) == nil {
					templates[id] = name
				}
			}
			rows.Close()
		}
	}

	storageNames := map[int64]string{}
	if ids := keysOf(storageIDs); len(ids) > 0 {
		if rows, err := d.pool.Query(ctx, `SELECT id,name FROM shared_storages WHERE id = ANY($1)`, ids); err == nil {
			for rows.Next() {
				var id int64
				var name string
				if rows.Scan(&id, &name) == nil {
					storageNames[id] = name
				}
			}
			rows.Close()
		}
	}

	for i := range list {
		e := &list[i]
		if m, ok := units[e.UnitID]; ok {
			e.UnitName = m.name
			e.UnitSlug = m.slug
		}
		if m, ok := users[e.UserID]; ok {
			e.Username = m.username
			e.DisplayName = m.displayName
		}
		if name, ok := templates[e.TemplateID]; ok {
			e.TemplateName = name
		}
		if name, ok := storageNames[e.SharedStorageID]; ok {
			e.SharedStorageName = name
		}
	}
	return list, nil
}

func keysOf(m map[int64]struct{}) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (d *DB) UpdateEnvStatus(ctx context.Context, id int64, status, message string) error {
	_, err := d.pool.Exec(ctx, `UPDATE environments SET status=$2,status_message=$3,updated_at=now() WHERE id=$1`, id, status, message)
	return err
}

func (d *DB) UpdateEnvNodePorts(ctx context.Context, id int64, sshPort, vncPort, coderPort, jupyterPort int32) error {
	_, err := d.pool.Exec(ctx, `UPDATE environments SET node_port_ssh=$2,node_port_vnc=$3,node_port_coder=$4,node_port_jupyter=$5,updated_at=now() WHERE id=$1`,
		id, sshPort, vncPort, coderPort, jupyterPort)
	return err
}

func (d *DB) UpdateEnvDesired(ctx context.Context, id int64, desired string) error {
	_, err := d.pool.Exec(ctx, `UPDATE environments SET desired_state=$2,updated_at=now() WHERE id=$1`, id, desired)
	return err
}

func (d *DB) UpdateEnvironmentConfig(ctx context.Context, id int64, name string, cpu, mem, storage int64, graphical, coderEnabled, jupyterEnabled bool, shmEnabled bool, shmMi int64,
	vncService string, vncPort int32, coderService string, coderPort int32, jupyterService string, jupyterPort int32,
	sshEnc, vncEnc, coderEnc, jupyterEnc, message string, services []models.EnvService,
	sharedStorageID int64, sharedPVCName, sharedMountPath string, sharedReadOnly bool) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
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

func (d *DB) DeleteEnvironmentRow(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM environments WHERE id=$1`, id)
	return err
}

// ---------- environment custom ports ----------

const envPortCols = `id,env_id,container_port,node_port,service_name,protocol,created_at`

func scanEnvPort(row pgx.Row) (*models.EnvPort, error) {
	var p models.EnvPort
	err := row.Scan(&p.ID, &p.EnvID, &p.ContainerPort, &p.NodePort, &p.ServiceName, &p.Protocol, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (d *DB) ListEnvPorts(ctx context.Context, envID int64) ([]models.EnvPort, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+envPortCols+` FROM env_ports WHERE env_id=$1 ORDER BY container_port, id`, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EnvPort{}
	for rows.Next() {
		p, err := scanEnvPort(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (d *DB) CountEnvPorts(ctx context.Context, envID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM env_ports WHERE env_id=$1`, envID).Scan(&n)
	return n, err
}

func (d *DB) GetEnvPort(ctx context.Context, envID, id int64) (*models.EnvPort, error) {
	return scanEnvPort(d.pool.QueryRow(ctx, `SELECT `+envPortCols+` FROM env_ports WHERE env_id=$1 AND id=$2`, envID, id))
}

func (d *DB) GetEnvPortByContainer(ctx context.Context, envID int64, containerPort int32, protocol string) (*models.EnvPort, error) {
	return scanEnvPort(d.pool.QueryRow(ctx, `SELECT `+envPortCols+` FROM env_ports WHERE env_id=$1 AND container_port=$2 AND protocol=$3`, envID, containerPort, protocol))
}

func (d *DB) CreateEnvPort(ctx context.Context, envID int64, containerPort, nodePort int32, serviceName, protocol string) (*models.EnvPort, error) {
	return scanEnvPort(d.pool.QueryRow(ctx, `INSERT INTO env_ports (env_id,container_port,node_port,service_name,protocol)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+envPortCols,
		envID, containerPort, nodePort, serviceName, protocol))
}

func (d *DB) UpdateEnvPortNodePort(ctx context.Context, id int64, nodePort int32) error {
	_, err := d.pool.Exec(ctx, `UPDATE env_ports SET node_port=$2 WHERE id=$1`, id, nodePort)
	return err
}

func (d *DB) DeleteEnvPort(ctx context.Context, envID, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM env_ports WHERE env_id=$1 AND id=$2`, envID, id)
	return err
}

func (d *DB) ListAllEnvPorts(ctx context.Context) ([]models.EnvPort, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+envPortCols+` FROM env_ports ORDER BY env_id, container_port, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EnvPort{}
	for rows.Next() {
		p, err := scanEnvPort(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// ---------- shared storages ----------

const sharedStorageCols = `id,user_id,unit_id,name,pvc_name,namespace,size_gi,scope,created_at,COALESCE((SELECT username FROM users WHERE users.id=shared_storages.user_id),''),COALESCE((SELECT display_name FROM users WHERE users.id=shared_storages.user_id),'')`

func scanSharedStorage(row pgx.Row) (*models.SharedStorage, error) {
	var s models.SharedStorage
	err := row.Scan(&s.ID, &s.UserID, &s.UnitID, &s.Name, &s.PVCName, &s.Namespace, &s.SizeGi, &s.Scope, &s.CreatedAt, &s.Username, &s.DisplayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) ListSharedStoragesByUser(ctx context.Context, userID int64) ([]models.SharedStorage, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+sharedStorageCols+` FROM shared_storages WHERE user_id=$1 AND scope='personal' ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SharedStorage{}
	for rows.Next() {
		s, err := scanSharedStorage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) ListUnitSharedStoragesByUnit(ctx context.Context, unitID int64) ([]models.SharedStorage, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+sharedStorageCols+` FROM shared_storages WHERE unit_id=$1 AND scope='unit' ORDER BY id DESC`, unitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SharedStorage{}
	for rows.Next() {
		s, err := scanSharedStorage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) GetSharedStorage(ctx context.Context, id int64) (*models.SharedStorage, error) {
	return scanSharedStorage(d.pool.QueryRow(ctx, `SELECT `+sharedStorageCols+` FROM shared_storages WHERE id=$1`, id))
}

func (d *DB) CreateSharedStorage(ctx context.Context, s *models.SharedStorage) (*models.SharedStorage, error) {
	return scanSharedStorage(d.pool.QueryRow(ctx, `INSERT INTO shared_storages (user_id,unit_id,name,pvc_name,namespace,size_gi,scope)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+sharedStorageCols,
		s.UserID, s.UnitID, s.Name, s.PVCName, s.Namespace, s.SizeGi, s.Scope))
}

func (d *DB) DeleteSharedStorageRow(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM shared_storages WHERE id=$1`, id)
	return err
}

func (d *DB) UpdateSharedStorageSize(ctx context.Context, id, sizeGi int64) error {
	_, err := d.pool.Exec(ctx, `UPDATE shared_storages SET size_gi=$2 WHERE id=$1`, id, sizeGi)
	return err
}

func (d *DB) SharedStorageNameExists(ctx context.Context, userID int64, name string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shared_storages WHERE user_id=$1 AND scope='personal' AND lower(name)=lower($2))`, userID, name).Scan(&exists)
	return exists, err
}

func (d *DB) UnitSharedStorageNameExists(ctx context.Context, unitID int64, name string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shared_storages WHERE unit_id=$1 AND scope='unit' AND lower(name)=lower($2))`, unitID, name).Scan(&exists)
	return exists, err
}

// SharedStoragePVCExists 判断命名空间内是否已有同名共享存储 PVC。
func (d *DB) SharedStoragePVCExists(ctx context.Context, namespace, pvcName string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shared_storages WHERE namespace=$1 AND pvc_name=$2)`, namespace, pvcName).Scan(&exists)
	return exists, err
}

// EnvironmentPVCExists 判断命名空间内是否已有同名的环境根文件系统 PVC。
func (d *DB) EnvironmentPVCExists(ctx context.Context, namespace, pvcName string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM environments WHERE namespace=$1 AND pvc_name=$2)`, namespace, pvcName).Scan(&exists)
	return exists, err
}

func (d *DB) CountEnvironmentsUsingSharedStorage(ctx context.Context, id int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM environments WHERE shared_storage_id=$1`, id).Scan(&n)
	return n, err
}

func (d *DB) CountSharedStoragesByUser(ctx context.Context, unitID, userID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE unit_id=$1 AND user_id=$2`, unitID, userID).Scan(&n)
	return n, err
}

func (d *DB) CountSharedStoragesByUnit(ctx context.Context, unitID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM shared_storages WHERE unit_id=$1`, unitID).Scan(&n)
	return n, err
}

// ---------- snapshots ----------

const snapshotCols = `id,env_id,name,description,k8s_name,status,size_bytes,error,created_at`

func scanSnapshot(row pgx.Row) (*models.Snapshot, error) {
	var s models.Snapshot
	err := row.Scan(&s.ID, &s.EnvID, &s.Name, &s.Description, &s.K8sName, &s.Status, &s.SizeBytes, &s.Error, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) SnapshotNameExists(ctx context.Context, envID int64, name string) (bool, error) {
	var exists bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM snapshots WHERE env_id=$1 AND lower(name)=lower($2))`, envID, name).Scan(&exists)
	return exists, err
}

func (d *DB) CountSnapshots(ctx context.Context, envID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM snapshots WHERE env_id=$1`, envID).Scan(&n)
	return n, err
}

func (d *DB) CreateSnapshot(ctx context.Context, envID int64, name, description, k8sName string) (*models.Snapshot, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked int64
	if err := tx.QueryRow(ctx, `SELECT id FROM environments WHERE id=$1 FOR UPDATE`, envID).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM snapshots WHERE env_id=$1`, envID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= SnapshotLimitPerEnv {
		return nil, ErrSnapshotLimit
	}
	snap, err := scanSnapshot(tx.QueryRow(ctx, `INSERT INTO snapshots (env_id,name,description,k8s_name,status)
		VALUES ($1,$2,$3,$4,'creating') RETURNING `+snapshotCols, envID, name, description, k8sName))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return snap, nil
}

func (d *DB) ListSnapshots(ctx context.Context, envID int64) ([]models.Snapshot, error) {
	rows, err := d.pool.Query(ctx, `SELECT `+snapshotCols+` FROM snapshots WHERE env_id=$1 ORDER BY id DESC`, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Snapshot{}
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) GetSnapshot(ctx context.Context, envID, id int64) (*models.Snapshot, error) {
	return scanSnapshot(d.pool.QueryRow(ctx, `SELECT `+snapshotCols+` FROM snapshots WHERE env_id=$1 AND id=$2`, envID, id))
}

func (d *DB) UpdateSnapshotStatus(ctx context.Context, id int64, status string, sizeBytes int64, errMsg string) error {
	_, err := d.pool.Exec(ctx, `UPDATE snapshots SET status=$2,size_bytes=$3,error=$4 WHERE id=$1`, id, status, sizeBytes, errMsg)
	return err
}

func (d *DB) DeleteSnapshotRow(ctx context.Context, envID, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM snapshots WHERE env_id=$1 AND id=$2`, envID, id)
	return err
}

// CPU/memory usage counts only environments whose pods are meant to be running,
// while storage usage counts every environment, including stopped ones.
func (d *DB) UsageByUnit(ctx context.Context, unitID int64) (models.Usage, error) {
	var u models.Usage
	err := d.pool.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(storage_gi),0) + COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1),0),
		count(*)
		FROM environments WHERE unit_id=$1`, unitID).Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.EnvCount)
	return u, err
}

func (d *DB) UsageByUser(ctx context.Context, unitID, userID int64) (models.Usage, error) {
	var u models.Usage
	err := d.pool.QueryRow(ctx, `SELECT
		COALESCE(sum(cpu_milli) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(mem_mi) FILTER (WHERE desired_state='running'),0),
		COALESCE(sum(storage_gi),0) + COALESCE((SELECT sum(size_gi) FROM shared_storages WHERE unit_id=$1 AND user_id=$2 AND scope='personal'),0),
		count(*)
		FROM environments WHERE unit_id=$1 AND user_id=$2`, unitID, userID).Scan(&u.CPUMilli, &u.MemMi, &u.StorageGi, &u.EnvCount)
	return u, err
}

func (d *DB) CountEnvironments(ctx context.Context) (int, int, error) {
	var total, running int
	err := d.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(CASE WHEN status='running' THEN 1 ELSE 0 END),0) FROM environments`).Scan(&total, &running)
	return total, running, err
}

// ---------- settings ----------

func (d *DB) GetPlatformLimits(ctx context.Context) (models.PlatformLimits, error) {
	var l models.PlatformLimits
	err := d.pool.QueryRow(ctx, `SELECT cpu_milli,mem_mi,storage_gi,ephemeral_storage_mi,allow_ephemeral FROM settings WHERE id=1`).Scan(&l.CPUMilli, &l.MemMi, &l.StorageGi, &l.EphemeralStorageMi, &l.AllowEphemeral)
	return l, err
}

func (d *DB) SetPlatformLimits(ctx context.Context, l models.PlatformLimits) error {
	_, err := d.pool.Exec(ctx, `UPDATE settings SET cpu_milli=$1,mem_mi=$2,storage_gi=$3,ephemeral_storage_mi=$4,allow_ephemeral=$5 WHERE id=1`, l.CPUMilli, l.MemMi, l.StorageGi, l.EphemeralStorageMi, l.AllowEphemeral)
	return err
}

// ---------- audit ----------

func (d *DB) Audit(ctx context.Context, userID int64, username, action, target, detail string) {
	_, _ = d.pool.Exec(ctx, `INSERT INTO audit_logs (user_id,username,action,target,detail) VALUES ($1,$2,$3,$4,$5)`,
		userID, username, action, target, detail)
}

type AuditLogFilter struct {
	Username string
	Action   string
	Keyword  string
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

func (d *DB) ListAuditLogs(ctx context.Context, f AuditLogFilter) ([]models.AuditLog, int64, error) {
	args := []any{}
	expand := func(expr string, values ...any) string {
		for _, v := range values {
			args = append(args, v)
			expr = strings.Replace(expr, "?", "$"+strconv.Itoa(len(args)), 1)
		}
		return expr
	}
	where := []string{"1=1"}
	if f.Username != "" {
		where = append(where, expand("username ILIKE ?", "%"+f.Username+"%"))
	}
	if f.Action != "" {
		where = append(where, expand("action = ?", f.Action))
	}
	if f.Keyword != "" {
		kw := "%" + f.Keyword + "%"
		where = append(where, expand("(username ILIKE ? OR action ILIKE ? OR target ILIKE ? OR detail ILIKE ?)", kw, kw, kw, kw))
	}
	if f.From != nil {
		where = append(where, expand("created_at >= ?", *f.From))
	}
	if f.To != nil {
		where = append(where, expand("created_at <= ?", *f.To))
	}
	clause := strings.Join(where, " AND ")

	var total int64
	if err := d.pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs WHERE "+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = 20
	}
	if f.PageSize > 500 {
		f.PageSize = 500
	}
	queryArgs := append(append([]any{}, args...), f.PageSize, (f.Page-1)*f.PageSize)
	limitIdx, offsetIdx := len(queryArgs)-1, len(queryArgs)
	rows, err := d.pool.Query(ctx,
		"SELECT id,user_id,username,action,target,detail,created_at FROM audit_logs WHERE "+clause+
			" ORDER BY created_at DESC, id DESC LIMIT $"+strconv.Itoa(limitIdx)+" OFFSET $"+strconv.Itoa(offsetIdx),
		queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []models.AuditLog{}
	for rows.Next() {
		var l models.AuditLog
		if err := rows.Scan(&l.ID, &l.UserID, &l.Username, &l.Action, &l.Target, &l.Detail, &l.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func (d *DB) CountAuditLogsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	var n int64
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE created_at < $1`, cutoff).Scan(&n)
	return n, err
}

func (d *DB) DeleteAuditLogsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := d.pool.Exec(ctx, `DELETE FROM audit_logs WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (d *DB) CountUnitTemplates(ctx context.Context, unitID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, `SELECT count(*) FROM templates WHERE scope='unit' AND unit_id=$1`, unitID).Scan(&n)
	return n, err
}
