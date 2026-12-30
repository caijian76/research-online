package models

import "time"

type User struct {
	ID              int64     `json:"id"`
	Username        string    `json:"username"`
	PasswordHash    string    `json:"-"`
	DisplayName     string    `json:"display_name"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	OAuthSub        string    `json:"oauth_sub"`
	IsPlatformAdmin bool      `json:"is_platform_admin"`
	CPUMilli        int64     `json:"cpu_milli"`
	MemMi           int64     `json:"mem_mi"`
	StorageGi       int64     `json:"storage_gi"`
	UsedCPUMilli    int64     `json:"used_cpu_milli"`
	UsedMemMi       int64     `json:"used_mem_mi"`
	UsedStorageGi   int64     `json:"used_storage_gi"`
	EnvCount        int       `json:"env_count"`
	Disabled        bool      `json:"disabled"`
	CreatedAt       time.Time `json:"created_at"`
}

type TemplateCategory struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Sort     int    `json:"sort"`
	RefCount int    `json:"ref_count"`
}

type TemplateService struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Port        int32  `json:"port"`
	Description string `json:"description"`
}

type Template struct {
	ID             int64             `json:"id"`
	CategoryID     int64             `json:"category_id"`
	CategoryCode   string            `json:"category_code"`
	CategoryName   string            `json:"category_name"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	Image          string            `json:"image"`
	ImageDisplay   string            `json:"image_display"`
	RootPV         bool              `json:"rootpv"`
	Ephemeral      bool              `json:"ephemeral"`
	CPUMilli       int64             `json:"cpu_milli"`
	MemMi          int64             `json:"mem_mi"`
	StorageGi      int64             `json:"storage_gi"`
	SSHPort        int32             `json:"ssh_port"`
	VNCPort        int32             `json:"vnc_port"`
	CoderPort      int32             `json:"coder_port"`
	JupyterPort    int32             `json:"jupyter_port"`
	Graphical      bool              `json:"graphical"`
	CoderEnabled   bool              `json:"coder_enabled"`
	JupyterEnabled bool              `json:"jupyter_enabled"`
	Enabled        bool              `json:"enabled"`
	Services       []TemplateService `json:"services"`

	CustomImageID     *int64 `json:"custom_image_id,omitempty"`
	CustomImageName   string `json:"custom_image_name,omitempty"`
	CustomImageTag    string `json:"custom_image_tag,omitempty"`
	CustomImageStatus string `json:"custom_image_status,omitempty"`

	Scope         string `json:"scope"`
	CreatedBy     int64  `json:"created_by,omitempty"`
	CreatedByName string `json:"created_by_name,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

type EnvService struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Port        int32  `json:"port"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type Environment struct {
	ID                 int64         `json:"id"`
	Name               string        `json:"name"`
	UserID             int64         `json:"user_id"`
	TemplateID         int64         `json:"template_id"`
	CustomImageID      *int64        `json:"custom_image_id,omitempty"`
	Namespace          string        `json:"namespace"`
	PodName            string        `json:"pod_name"`
	PVCName            string        `json:"pvc_name"`
	SharedStorageID    int64         `json:"shared_storage_id"`
	SharedPVCName      string        `json:"shared_pvc_name"`
	SharedMountPath    string        `json:"shared_mount_path"`
	SharedReadOnly     bool          `json:"shared_read_only"`
	SSHService         string        `json:"ssh_service"`
	VNCService         string        `json:"vnc_service"`
	CoderService       string        `json:"coder_service"`
	JupyterService     string        `json:"jupyter_service"`
	Image              string        `json:"image"`
	ImageDisplay       string        `json:"image_display"`
	ImagePinned        string        `json:"-"`
	CPUMilli           int64         `json:"cpu_milli"`
	MemMi              int64         `json:"mem_mi"`
	StorageGi          int64         `json:"storage_gi"`
	RootPV             bool          `json:"rootpv"`
	Graphical          bool          `json:"graphical"`
	CoderEnabled       bool          `json:"coder_enabled"`
	JupyterEnabled     bool          `json:"jupyter_enabled"`
	ShmEnabled         bool          `json:"shm_enabled"`
	ShmMi              int64         `json:"shm_mi"`
	SSHPort            int32         `json:"ssh_port"`
	VNCPort            int32         `json:"vnc_port"`
	CoderPort          int32         `json:"coder_port"`
	JupyterPort        int32         `json:"jupyter_port"`
	NodePortSSH        int32         `json:"node_port_ssh"`
	NodePortVNC        int32         `json:"node_port_vnc"`
	NodePortCoder      int32         `json:"node_port_coder"`
	NodePortJupyter    int32         `json:"node_port_jupyter"`
	SSHUser            string        `json:"ssh_user"`
	SSHPasswordEnc     string        `json:"-"`
	VNCPasswordEnc     string        `json:"-"`
	CoderPasswordEnc   string        `json:"-"`
	JupyterPasswordEnc string        `json:"-"`
	DesiredState       string        `json:"desired_state"`
	Operation          string        `json:"-"`
	OperationStartedAt *time.Time    `json:"-"`
	Status             string        `json:"status"`
	StatusMessage      string        `json:"status_message"`
	CreatedAt          time.Time     `json:"created_at"`
	UpdatedAt          time.Time     `json:"updated_at"`
	Username           string        `json:"username,omitempty"`
	DisplayName        string        `json:"display_name,omitempty"`
	TemplateName       string        `json:"template_name,omitempty"`
	SharedStorageName  string        `json:"shared_storage_name,omitempty"`
	EphemeralStorageMi int64         `json:"-"`
	TemplateGraphical  *bool         `json:"template_graphical"`
	TemplateCoder      *bool         `json:"template_coder_enabled"`
	TemplateJupyter    *bool         `json:"template_jupyter_enabled"`
	Services           []EnvService  `json:"services"`
	Ports              []PortMapping `json:"ports,omitempty"`
}

type EnvironmentView struct {
	Environment
	SSHConnection     *SSHConnection     `json:"ssh,omitempty"`
	VNCConnection     *VNCConnection     `json:"vnc,omitempty"`
	CoderConnection   *ServiceConnection `json:"coder,omitempty"`
	JupyterConnection *ServiceConnection `json:"jupyter,omitempty"`
}

// EnvPort is a user-defined container port exposed through a NodePort Service.
type EnvPort struct {
	ID            int64     `json:"id"`
	EnvID         int64     `json:"env_id"`
	ContainerPort int32     `json:"container_port"`
	NodePort      int32     `json:"node_port"`
	ServiceName   string    `json:"service_name"`
	Protocol      string    `json:"protocol"`
	CreatedAt     time.Time `json:"created_at"`
}

// PortMapping is a row in the environment port mapping view. Builtin mappings
// (SSH / VNC) are managed by the platform and cannot be deleted.
type PortMapping struct {
	ID            int64  `json:"id"`
	Kind          string `json:"kind"` // ssh | vnc | coder | jupyter | custom
	Name          string `json:"name"`
	ContainerPort int32  `json:"container_port"`
	NodePort      int32  `json:"node_port"`
	Protocol      string `json:"protocol"`
	Builtin       bool   `json:"builtin"`
	Internal      bool   `json:"internal"`
	Address       string `json:"address"`
}

type PortListView struct {
	Items  []PortMapping `json:"items"`
	Max    int           `json:"max"`
	Host   string        `json:"host"`
	Count  int           `json:"count"`
	CanAdd bool          `json:"can_add"`
}

// SharedStorage 是用户创建的 RWX 共享存储，环境可只读或读写挂载到指定目录。
// Scope 为 personal（个人）或 unit（团队共享），团队共享仅创建者可读写挂载。
type SharedStorage struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	Name        string    `json:"name"`
	PVCName     string    `json:"pvc_name"`
	Namespace   string    `json:"namespace"`
	SizeGi      int64     `json:"size_gi"`
	Scope       string    `json:"scope"`
	Status      string    `json:"pvc_status,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	Username    string    `json:"username,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
}

type Snapshot struct {
	ID          int64     `json:"id"`
	EnvID       int64     `json:"env_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	K8sName     string    `json:"k8s_name"`
	Status      string    `json:"status"`
	SizeBytes   int64     `json:"size_bytes"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type AuditLog struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Username  string    `json:"username"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

type SSHConnection struct {
	Host     string `json:"host"`
	Port     int32  `json:"port"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	Command  string `json:"command"`
}

type VNCConnection struct {
	URL      string `json:"url"`
	Host     string `json:"host"`
	Port     int32  `json:"port"`
	Password string `json:"password,omitempty"`
}

type ServiceConnection struct {
	URL      string `json:"url"`
	Host     string `json:"host"`
	Port     int32  `json:"port"`
	Password string `json:"password,omitempty"`
}

type Usage struct {
	CPUMilli           int64 `json:"cpu_milli"`
	MemMi              int64 `json:"mem_mi"`
	StorageGi          int64 `json:"storage_gi"`
	StorageAllocatedGi int64 `json:"storage_allocated_gi,omitempty"`
	EnvCount           int   `json:"env_count"`
}

type PlatformLimits struct {
	CPUMilli           int64 `json:"cpu_milli"`
	MemMi              int64 `json:"mem_mi"`
	StorageGi          int64 `json:"storage_gi"`
	EphemeralStorageMi int64 `json:"ephemeral_storage_mi"`
	AllowEphemeral     bool  `json:"allow_ephemeral"`
	MaxEnvCPUMilli     int64   `json:"max_env_cpu_milli"`
	MaxEnvMemMi        int64   `json:"max_env_mem_mi"`
	MaxEnvStorageGi    int64   `json:"max_env_storage_gi"`
	CPUOvercommitRatio float64 `json:"cpu_overcommit_ratio"`
	MemOvercommitRatio float64 `json:"mem_overcommit_ratio"`
}

type NodeInfo struct {
	Name     string `json:"name"`
	CPUMilli int64  `json:"cpu_milli"`
	MemMi    int64  `json:"mem_mi"`
	Ready    bool   `json:"ready"`
	Role     string `json:"role"`
}

type Overview struct {
	Nodes              []NodeInfo     `json:"nodes"`
	ClusterCPUMilli    int64          `json:"cluster_cpu_milli"`
	ClusterMemMi       int64          `json:"cluster_mem_mi"`
	PlatformLimits     PlatformLimits `json:"platform_limits"`
	Allocated          PlatformLimits `json:"allocated"`
	UserCount          int            `json:"user_count"`
	WorkerCount        int            `json:"worker_count"`
	EnvCount           int            `json:"env_count"`
	RunningEnvCount    int            `json:"running_env_count"`
	StorageClass       string         `json:"storage_class"`
	SharedStorageClass string         `json:"shared_storage_class"`
}

type CustomImage struct {
	ID                 int64      `json:"id"`
	Name               string     `json:"name"`
	Description        string     `json:"description"`
	Repository         string     `json:"repository"`
	Tag                string     `json:"tag"`
	ImageRef           string     `json:"image_ref"`
	Status             string     `json:"status"`
	BaseImageRef       string     `json:"base_image_ref"`
	BaseImageDigest    string     `json:"base_image_digest"`
	Architecture       string     `json:"architecture"`
	ManifestDigest     string     `json:"manifest_digest"`
	ConfigDigest       string     `json:"config_digest"`
	LayerDigest        string     `json:"layer_digest"`
	CompressedSize     int64      `json:"compressed_size"`
	UncompressedSize   int64      `json:"uncompressed_size"`
	SourceSnapshotID   int64      `json:"source_snapshot_id"`
	SourceSnapshotName string     `json:"source_snapshot_name"`
	SourceEnvID        int64      `json:"source_env_id"`
	SourceEnvName      string     `json:"source_env_name"`
	SourceEnvNamespace string     `json:"source_env_namespace"`
	SourceEnvPodName   string     `json:"source_env_pod_name"`
	SourceTemplateID   int64      `json:"source_template_id"`
	SourceTemplateName string     `json:"source_template_name"`
	CreatedBy          int64      `json:"created_by"`
	CreatedByName      string     `json:"created_by_name"`
	CreatedAt          time.Time  `json:"created_at"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	FinishedAt         *time.Time `json:"finished_at,omitempty"`
	BuildJobNamespace  string     `json:"build_job_namespace"`
	BuildJobName       string     `json:"build_job_name"`
	BuildPVCName       string     `json:"build_pvc_name"`
	Error              string     `json:"error"`
	RetiredAt          *time.Time `json:"retired_at,omitempty"`
	RetiredByName      string     `json:"retired_by_name,omitempty"`
	PurgedAt           *time.Time `json:"purged_at,omitempty"`
	PurgedByName       string     `json:"purged_by_name,omitempty"`
	TemplateRefs       int        `json:"template_refs"`
	EnvRefs            int        `json:"env_refs"`
}

type HelpDoc struct {
	ID            int64     `json:"id"`
	Slug          string    `json:"slug"`
	Title         string    `json:"title"`
	GroupName     string    `json:"group_name"`
	Sort          int       `json:"sort"`
	Content       string    `json:"content"`
	Published     bool      `json:"published"`
	UpdatedBy     int64     `json:"updated_by"`
	UpdatedByName string    `json:"updated_by_name,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type HelpDocGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sort int    `json:"sort"`
}

type HelpAsset struct {
	ID             int64     `json:"id"`
	Filename       string    `json:"filename"`
	ContentType    string    `json:"content_type"`
	SizeBytes      int64     `json:"size_bytes"`
	UploadedBy     int64     `json:"uploaded_by"`
	UploadedByName string    `json:"uploaded_by_name,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Message struct {
	ID          int64      `json:"id"`
	BatchID     int64      `json:"batch_id"`
	SenderID    int64      `json:"sender_id"`
	SenderName  string     `json:"sender_name"`
	RecipientID int64      `json:"recipient_id"`
	Category    string     `json:"category"`
	Title       string     `json:"title"`
	Content     string     `json:"content"`
	Link        string     `json:"link"`
	ReadAt      *time.Time `json:"read_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

type MessageBatch struct {
	ID             int64     `json:"id"`
	SenderID       int64     `json:"sender_id"`
	SenderName     string    `json:"sender_name"`
	Category       string    `json:"category"`
	Title          string    `json:"title"`
	Content        string    `json:"content"`
	Link           string    `json:"link"`
	RecipientCount int       `json:"recipient_count"`
	CreatedAt      time.Time `json:"created_at"`
}

type ResourceRequest struct {
	ID             int64      `json:"id"`
	UserID         int64      `json:"user_id"`
	Username       string     `json:"username"`
	DisplayName    string     `json:"display_name"`
	CPUMilli       int64      `json:"cpu_milli"`
	MemMi          int64      `json:"mem_mi"`
	StorageGi      int64      `json:"storage_gi"`
	GPUGi          int64      `json:"gpu_gib"`
	Reason         string     `json:"reason"`
	Status         string     `json:"status"`
	ReviewedBy     int64      `json:"reviewed_by"`
	ReviewedByName string     `json:"reviewed_by_name"`
	ReviewNote     string     `json:"review_note"`
	CreatedAt      time.Time  `json:"created_at"`
	ReviewedAt     *time.Time `json:"reviewed_at"`
}

type SourceSnapshot struct {
	SnapshotID       int64     `json:"snapshot_id"`
	SnapshotName     string    `json:"snapshot_name"`
	Description      string    `json:"description"`
	K8sName          string    `json:"k8s_name"`
	Status           string    `json:"status"`
	SizeBytes        int64     `json:"size_bytes"`
	CreatedAt        time.Time `json:"created_at"`
	EnvID            int64     `json:"env_id"`
	EnvName          string    `json:"env_name"`
	PodName          string    `json:"pod_name"`
	PVCName          string    `json:"pvc_name"`
	Namespace        string    `json:"namespace"`
	UserID           int64     `json:"user_id"`
	Username         string    `json:"username"`
	TemplateID       int64     `json:"template_id"`
	TemplateName     string    `json:"template_name"`
	Image            string    `json:"image"`
	RootPV           bool      `json:"rootpv"`
	Buildable        bool      `json:"buildable"`
	BuildBlockReason string    `json:"build_block_reason,omitempty"`
	ActiveBuilds     int       `json:"active_builds"`
}
