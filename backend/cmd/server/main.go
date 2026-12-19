package main

import (
	"context"
	"errors"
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
	log.Printf("database ready, platform admin user: %s", cfg.AdminUsername)

	kc, err := kube.New(cfg.StorageClass, cfg.SharedStorageClass, cfg.PublicHost, cfg.UnitNSPrefix)
	if err != nil {
		log.Fatalf("init kubernetes client: %v", err)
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
	reconcileUnitNamespaces(reconcileCtx, database, kc)
	reconcileOrphanEnvironments(reconcileCtx, database, kc)
	reconcileCancel()
	am, err := auth.New(cfg.JWTSecret, cfg.SecretKey)
	if err != nil {
		log.Fatalf("init auth: %v", err)
	}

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
	list, err := database.ListEnvironments(parent, 0, 0)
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

func reconcileUnitNamespaces(parent context.Context, database *db.DB, kc *kube.Client) {
	units, err := database.ListUnits(parent)
	if err != nil {
		log.Printf("reconcile unit namespaces: list units: %v", err)
		return
	}
	failed := 0
	for _, u := range units {
		unitCtx, cancel := context.WithTimeout(parent, 10*time.Second)
		err := kc.EnsureUnitNamespace(unitCtx, u.Name, u.Slug, u.Namespace, u.CPUMilli, u.MemMi, u.StorageGi)
		cancel()
		if err != nil {
			failed++
			log.Printf("reconcile unit namespace %s: %v", u.Namespace, err)
		}
	}
	log.Printf("reconciled unit namespaces: %d total, %d failed", len(units), failed)
}
