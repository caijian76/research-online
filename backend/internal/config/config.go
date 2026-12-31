package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr         string
	DatabaseURL        string
	JWTSecret          string
	SecretKey          string
	PublicHost         string
	WorkspaceNamespace string
	UnitNSPrefix       string
	MigrationHelperImage string
	StorageClass       string
	SharedStorageClass string
	AdminUsername      string
	AdminPassword      string
	PlatformStorageGi  int64

	PlatformArch string

	CustomImagesEnabled          bool
	CustomImageRegistry          string
	CustomImageRepository        string
	CustomImageBuilderImage      string
	CustomImageRegistryAuth      string
	CustomImageRegistryInsecure  bool
	CustomImageRegistryAliasHost string
	CustomImageRegistryAliasIP   string
	CustomImageBuildTimeout      time.Duration
	CustomImageMaxConcurrent     int
	CustomImageMaxLayerBytes     int64

	OAuthEducoderEnabled     bool
	OAuthEducoderClientID    string
	OAuthEducoderClientSecret string
	OAuthEducoderAuthURL     string
	OAuthEducoderTokenURL    string
	OAuthEducoderUserinfoURL string
	OAuthEducoderRedirectURI string
	OAuthEducoderSessionUserinfoURL string
	OAuthEducoderScope       string
	OAuthEducoderAutoCreate  bool
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func getenvBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

func Load() Config {
	storageGi, _ := strconv.ParseInt(getenv("PLATFORM_STORAGE_GI", "60"), 10, 64)
	if storageGi <= 0 {
		storageGi = 60
	}
	timeoutMin, _ := strconv.Atoi(getenv("CUSTOM_IMAGE_BUILD_TIMEOUT_MINUTES", "30"))
	if timeoutMin <= 0 {
		timeoutMin = 30
	}
	maxConcurrent, _ := strconv.Atoi(getenv("CUSTOM_IMAGE_MAX_CONCURRENT", "2"))
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	maxLayerGi, _ := strconv.ParseInt(getenv("CUSTOM_IMAGE_MAX_LAYER_GI", "5"), 10, 64)
	if maxLayerGi <= 0 {
		maxLayerGi = 5
	}
	registry := strings.TrimSpace(getenv("CUSTOM_IMAGE_REGISTRY", "sealos.hub:5000"))
	repoPath := strings.TrimSpace(getenv("CUSTOM_IMAGE_REPOSITORY", "research-platform/custom-images"))
	fullRepo := strings.TrimSuffix(registry, "/") + "/" + strings.Trim(repoPath, "/")
	arch := strings.TrimSpace(getenv("PLATFORM_ARCH", "amd64"))
	aliasHost := strings.TrimSpace(getenv("CUSTOM_IMAGE_REGISTRY_ALIAS_HOST", ""))
	if aliasHost == "" {
		aliasHost = registry
		if i := strings.Index(aliasHost, ":"); i > 0 {
			aliasHost = aliasHost[:i]
		}
	}
	return Config{
		ListenAddr:         getenv("LISTEN_ADDR", ":8080"),
		DatabaseURL:        getenv("DATABASE_URL", "postgres://research:research@localhost:5432/research?sslmode=disable"),
		JWTSecret:          getenv("JWT_SECRET", "research-platform-dev-jwt-secret-change-me"),
		SecretKey:          getenv("SECRET_KEY", ""),
		PublicHost:           getenv("PUBLIC_HOST", ""),
		WorkspaceNamespace:   getenv("WORKSPACE_NAMESPACE", "research-platform"),
		UnitNSPrefix:         getenv("UNIT_NS_PREFIX", "research-unit-"),
		MigrationHelperImage: getenv("MIGRATION_HELPER_IMAGE", "registry.cn-hangzhou.aliyuncs.com/jackc/ubuntu-24-allinone:v0.4.3"),
		StorageClass:       getenv("STORAGE_CLASS", "rook-ceph-block"),
		SharedStorageClass: getenv("SHARED_STORAGE_CLASS", "rook-cephfs"),
		AdminUsername:      getenv("ADMIN_USERNAME", "admin"),
		AdminPassword:      getenv("ADMIN_PASSWORD", "Admin@12345"),
		PlatformStorageGi:  storageGi,
		PlatformArch:       arch,

		CustomImagesEnabled:          getenvBool("CUSTOM_IMAGES_ENABLED", false),
		CustomImageRegistry:          registry,
		CustomImageRepository:        fullRepo,
		CustomImageBuilderImage:      getenv("CUSTOM_IMAGE_BUILDER_IMAGE", "ghcr.io/caijian76/research-image-builder:0.8.2"),
		CustomImageRegistryAuth:      getenv("CUSTOM_IMAGE_REGISTRY_AUTH_FILE", ""),
		CustomImageRegistryInsecure:  getenvBool("CUSTOM_IMAGE_REGISTRY_INSECURE", true),
		CustomImageRegistryAliasHost: aliasHost,
		CustomImageRegistryAliasIP:   strings.TrimSpace(getenv("CUSTOM_IMAGE_REGISTRY_ALIAS_IP", "")),
		CustomImageBuildTimeout:      time.Duration(timeoutMin) * time.Minute,
		CustomImageMaxConcurrent:     maxConcurrent,
		CustomImageMaxLayerBytes:     maxLayerGi * 1024 * 1024 * 1024,

		OAuthEducoderEnabled:      getenvBool("OAUTH_EDUCODER_ENABLED", false),
		OAuthEducoderClientID:     getenv("OAUTH_EDUCODER_CLIENT_ID", ""),
		OAuthEducoderClientSecret: getenv("OAUTH_EDUCODER_CLIENT_SECRET", ""),
		OAuthEducoderAuthURL:      getenv("OAUTH_EDUCODER_AUTH_URL", "https://data.educoder.net/oauth/authorize"),
		OAuthEducoderTokenURL:     getenv("OAUTH_EDUCODER_TOKEN_URL", "https://data.educoder.net/oauth/token"),
		OAuthEducoderUserinfoURL:  getenv("OAUTH_EDUCODER_USERINFO_URL", "https://data.educoder.net/oauth2/get_user_info.json"),
		OAuthEducoderRedirectURI:  getenv("OAUTH_EDUCODER_REDIRECT_URI", ""),
		OAuthEducoderSessionUserinfoURL: getenv("OAUTH_EDUCODER_SESSION_USERINFO_URL", "https://data.educoder.net/api/users/get_user_info.json"),
		OAuthEducoderScope:        getenv("OAUTH_EDUCODER_SCOPE", "openid profile email"),
		OAuthEducoderAutoCreate:   getenvBool("OAUTH_EDUCODER_AUTO_CREATE", true),
	}
}
