package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"research-platform/backend/internal/api"
	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/config"
	"research-platform/backend/internal/db"
	"research-platform/backend/internal/kube"
)

// version is injected at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	migrateWorkspaceFlag := flag.Bool("migrate-workspace", false, "把旧团队命名空间中的环境/共享存储/快照迁移到统一工作区命名空间")
	migrateDryRun := flag.Bool("migrate-dry-run", false, "仅输出迁移计划，不执行变更")
	migrateCleanup := flag.Bool("migrate-cleanup", false, "迁移成功后删除旧团队命名空间")
	flag.Parse()

	cfg := config.Load()
	log.Printf("research platform backend starting")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var database *db.DB
	var err error
	for i := 0; i < 45; i++ {
		database, err = db.Open(ctx, cfg.DatabaseURL)
		if err == nil {
			break
		}
		log.Printf("waiting for postgres: %v", err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		log.Fatalf("migrate database: %v", err)
	}
	if err := database.Seed(ctx, cfg.AdminUsername, cfg.AdminPassword); err != nil {
		log.Fatalf("seed database: %v", err)
	}
	if err := database.SeedHelpDocs(ctx, db.DefaultHelpDocs()); err != nil {
		log.Fatalf("seed help docs: %v", err)
	}
	if err := database.SyncHelpDocGroups(ctx, []string{
		"简介", "快速开始", "使用指南", "平台管理", "运维部署", "开发者参考", "API 参考",
	}); err != nil {
		log.Fatalf("sync help doc groups: %v", err)
	}
	log.Printf("database ready, platform admin user: %s", cfg.AdminUsername)

	kc, err := kube.New(cfg.StorageClass, cfg.SharedStorageClass, cfg.PublicHost, cfg.UnitNSPrefix, cfg.WorkspaceNamespace)
	if err != nil {
		log.Fatalf("init kubernetes client: %v", err)
	}
	am, err := auth.New(cfg.JWTSecret, cfg.SecretKey)
	if err != nil {
		log.Fatalf("init auth: %v", err)
	}
	if *migrateWorkspaceFlag {
		migrateCtx, migrateCancel := context.WithTimeout(context.Background(), 4*time.Hour)
		if err := migrateWorkspace(migrateCtx, database, kc, am, cfg, migrateOptions{DryRun: *migrateDryRun, Cleanup: *migrateCleanup}); err != nil {
			migrateCancel()
			log.Fatalf("migrate workspace: %v", err)
		}
		migrateCancel()
		log.Printf("workspace migration finished")
		return
	}
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := checkStartupDependencies(checkCtx, database, kc); err != nil {
		checkCancel()
		log.Fatalf("startup dependency check failed: %v", err)
	}
	checkCancel()
	// 启动共享 informer 并等待初始缓存同步，确保对外服务时 lister 已就绪。
	informerStop := make(chan struct{})
	if err := kc.StartInformers(informerStop); err != nil {
		log.Fatalf("start kubernetes informers: %v", err)
	}
	defer close(informerStop)
	reconcileCtx, reconcileCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	limits, err := database.GetPlatformLimits(reconcileCtx)
	if err != nil {
		log.Printf("load platform limits: %v", err)
	} else {
		if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
			if nodes, _, _, capErr := kc.NodeCapacity(reconcileCtx); capErr == nil {
				cpuRatio, memRatio := limits.CPUOvercommitRatio, limits.MemOvercommitRatio
				if cpuRatio < 1 {
					cpuRatio = 1
				}
				if memRatio < 1 {
					memRatio = 1
				}
				cpu, mem, _ := kube.CalculatePlatformLimits(nodes, cpuRatio, memRatio)
				limits, _ = database.InitPlatformLimitsIfEmpty(reconcileCtx, cpu, mem, cfg.PlatformStorageGi)
			}
		}
		if err := kc.EnsureWorkspaceNamespace(reconcileCtx, cfg.WorkspaceNamespace, limits.CPUMilli, limits.MemMi, limits.StorageGi); err != nil {
			log.Printf("ensure workspace namespace %s: %v", cfg.WorkspaceNamespace, err)
		}
	}
	reconcileOrphanEnvironments(reconcileCtx, database, kc)
	reconcileCancel()

	server := api.New(database, kc, am, cfg, version)
	server.StartImageWorker(informerStop)
	// Pod 状态变化（环境启停等）由 informer 捕获后，广播 environments 信号，
	// 前端据此实时刷新，替代原来的 10 秒轮询。
	kc.SetPodChangeHandler(func() { server.Broadcast("environments", "env", "overview") })
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Printf("bye")
}

func checkStartupDependencies(ctx context.Context, database *db.DB, kc *kube.Client) error {
	var errs []error
	if err := database.Ping(ctx); err != nil {
		log.Printf("startup dependency check failed: database: %v", err)
		errs = append(errs, fmt.Errorf("database: %w", err))
	} else {
		log.Printf("startup dependency check ok: database")
	}
	if err := kc.CheckDependencies(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func reconcileOrphanEnvironments(parent context.Context, database *db.DB, kc *kube.Client) {
	list, err := database.ListEnvironments(parent, 0)
	if err != nil {
		log.Printf("reconcile orphan environments: list environments: %v", err)
		return
	}
	existing := map[string]map[string]bool{}
	for _, e := range list {
		if existing[e.Namespace] == nil {
			existing[e.Namespace] = map[string]bool{}
		}
		existing[e.Namespace][e.PodName] = true
	}
	deleted, err := kc.CleanupOrphanEnvironmentResources(parent, existing)
	if err != nil {
		log.Printf("reconcile orphan environments: %v (deleted=%d)", err, deleted)
		return
	}
	if deleted > 0 {
		log.Printf("reconciled orphan environment resources: %d deleted", deleted)
	}
}
