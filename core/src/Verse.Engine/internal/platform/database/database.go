package database

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	drivemodel "github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/drive/model"
	instancemodel "github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/instance/model"
	usermodel "github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/module/user/model"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/cache"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/mode"
	"github.com/valkey-io/valkey-go"
	"github.com/valkey-io/valkey-go/valkeycompat"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type Clients struct {
	DB *gorm.DB
	// Valkey is the native Valkey client behind the KV cache and the
	// cross-process event bridge. Nil in lite/databaseless modes.
	Valkey valkey.Client
	// Cache is the KV store services use. Production wraps Valkey;
	// lite mode uses the in-process memory cache.
	Cache cache.Cache
	// Mode records which runtime mode opened these clients.
	Mode mode.Mode
}

func Open(cfg config.Config) (*Clients, error) {
	if err := ensureServices(cfg); err != nil {
		return nil, err
	}

	db, err := openPostgres(cfg)
	if err != nil {
		return nil, err
	}

	vk, err := valkey.NewClient(valkey.ClientOption{
		InitAddress: []string{cfg.RedisAddr},
		Password:    cfg.RedisPassword,
		SelectDB:    cfg.RedisDB,
	})
	if err != nil {
		return nil, err
	}
	adapter := valkeycompat.NewAdapter(vk)
	if err := adapter.Ping(context.Background()).Err(); err != nil {
		vk.Close()
		return nil, err
	}

	if err := db.AutoMigrate(
		&instancemodel.InstanceSetting{},
		&usermodel.User{},
		&usermodel.UserGroup{},
		&usermodel.PubIDChange{},
		&drivemodel.DriveFile{},
		&drivemodel.DriveUsage{},
	); err != nil {
		return nil, err
	}

	if err := SeedUserGroups(db); err != nil {
		return nil, err
	}

	created, err := SeedAdministrator(db, ProductionAdministrator)
	if err != nil {
		return nil, err
	}
	if created {
		log.Printf("[db] seeded administrator account: %s (email: %s, group: %s) — see startup banner for one-time credential",
			ProductionAdministrator.Username, ProductionAdministrator.Email, AdministratorGroupName)
	}

	return &Clients{DB: db, Valkey: vk, Cache: cache.NewValkeyCache(adapter), Mode: mode.Production}, nil
}

func ensureServices(cfg config.Config) error {
	pgErr := probePostgres(cfg)
	redisErr := probeRedis(cfg)
	if pgErr == nil && redisErr == nil {
		return nil
	}

	pgHost, pgPort := normalizeHostPort(cfg.DBHost, cfg.DBPort)
	redisHost, redisPort := splitRedisAddr(cfg.RedisAddr)

	pgPortBusy := pgErr != nil && isTCPPortBusy(pgHost, pgPort)
	redisPortBusy := redisErr != nil && isTCPPortBusy(redisHost, redisPort)
	if pgPortBusy || redisPortBusy {
		scriptHint := "scripts/container/initDatabase.sh"
		if isWindows() {
			scriptHint = "scripts/container/initDatabase.ps1"
		}

		return fmt.Errorf(
			"detected an existing service on the configured database ports, but Asagity could not use it: postgres=%v redis=%v; configure alternate project ports with %s and then restart",
			pgErr,
			redisErr,
			scriptHint,
		)
	}

	projectRoot, err := findProjectRoot()
	if err != nil {
		return err
	}

	composeCommand, err := detectComposeCommand()
	if err != nil {
		scriptHint := filepath.Join(projectRoot, "scripts", "container", "initDatabase.sh")
		if isWindows() {
			scriptHint = filepath.Join(projectRoot, "scripts", "container", "initDatabase.ps1")
		}

		return fmt.Errorf(
			"postgres/redis are unavailable and Docker is not ready: %w; install Docker or configure the database manually with %s",
			err,
			scriptHint,
		)
	}

	if err := runComposeUp(projectRoot, composeCommand); err != nil {
		return err
	}

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if probePostgres(cfg) == nil && probeRedis(cfg) == nil {
			return nil
		}

		time.Sleep(3 * time.Second)
	}

	return errors.New("docker compose started, but PostgreSQL/Redis did not become ready in time")
}

func openPostgres(cfg config.Config) (*gorm.DB, error) {
	dsn := fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=%s",
		cfg.DBHost,
		cfg.DBUser,
		cfg.DBPassword,
		cfg.DBName,
		cfg.DBPort,
		cfg.TimeZone,
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, err
	}

	return db, nil
}

func probePostgres(cfg config.Config) error {
	db, err := openPostgres(cfg)
	if err != nil {
		return err
	}

	sqlDB, err := db.DB()
	if err == nil {
		_ = sqlDB.Close()
	}

	return nil
}

func probeRedis(cfg config.Config) error {
	vk, err := valkey.NewClient(valkey.ClientOption{
		InitAddress: []string{cfg.RedisAddr},
		Password:    cfg.RedisPassword,
		SelectDB:    cfg.RedisDB,
	})
	if err != nil {
		return err
	}
	defer vk.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return valkeycompat.NewAdapter(vk).Ping(ctx).Err()
}

func ProbePostgres(cfg config.Config) error {
	pgHost, pgPort := normalizeHostPort(cfg.DBHost, cfg.DBPort)
	if !isTCPPortBusy(pgHost, pgPort) {
		return fmt.Errorf("postgresql port %s:%s is not reachable", pgHost, pgPort)
	}
	return probePostgres(cfg)
}

func ProbeRedis(cfg config.Config) error {
	redisHost, redisPort := splitRedisAddr(cfg.RedisAddr)
	if !isTCPPortBusy(redisHost, redisPort) {
		return fmt.Errorf("redis port %s:%s is not reachable", redisHost, redisPort)
	}
	return probeRedis(cfg)
}

func isTCPPortBusy(host string, port string) bool {
	address := net.JoinHostPort(host, port)
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		return false
	}

	_ = conn.Close()
	return true
}

func splitRedisAddr(addr string) (string, string) {
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		return normalizeHostPort(host, port)
	}

	if strings.Count(addr, ":") == 1 {
		parts := strings.SplitN(addr, ":", 2)
		return normalizeHostPort(parts[0], parts[1])
	}

	return "127.0.0.1", "6379"
}

func normalizeHostPort(host string, port string) (string, string) {
	if host == "" || host == "localhost" {
		host = "127.0.0.1"
	}

	if port == "" {
		port = "0"
	}

	return host, port
}

func findProjectRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	dir := cwd
	for {
		for _, name := range []string{"docker-compose.yml", "docker-compose.yaml"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return dir, nil
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "container")); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not locate project root containing docker-compose.yaml")
		}

		dir = parent
	}
}

func detectComposeCommand() ([]string, error) {
	// Compose v2 (`docker compose`) is the only supported entrypoint. The
	// deprecated standalone `docker-compose` v1 binary is no longer probed.
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		return nil, fmt.Errorf("docker compose v2 is required for self-healing: %w", err)
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		return nil, fmt.Errorf("docker daemon is not available: %w", err)
	}
	return []string{"docker", "compose"}, nil
}

// composeServiceNames returns the services started by the self-healing path.
// It can be overridden with a space-separated list, e.g. when a deployment
// renames the cache service.
func composeServiceNames() []string {
	if raw := strings.TrimSpace(os.Getenv("ASAGITY_COMPOSE_SERVICES")); raw != "" {
		return strings.Fields(raw)
	}
	return []string{"postgres", "valkey"}
}

// composeProjectName mirrors the ASAGITY_COMPOSE_PREFIX used by compose files
// for container and volume names, so self-healing starts resources under the
// same project rather than the compose file's directory name.
func composeProjectName() string {
	if raw := strings.TrimSpace(os.Getenv("ASAGITY_COMPOSE_PREFIX")); raw != "" {
		return raw
	}
	return "asagity"
}

func runComposeUp(projectRoot string, baseCommand []string) error {
	if len(baseCommand) == 0 {
		return errors.New("compose command is empty")
	}
	// Only the fixed binary returned by detectComposeCommand is allowed, to
	// avoid arbitrary command execution (gosec G204).
	if baseCommand[0] != "docker" {
		return fmt.Errorf("unsupported compose command: %q", baseCommand[0])
	}
	args := append([]string{}, baseCommand[1:]...)
	args = append(args, "-p", composeProjectName(), "up", "-d")
	args = append(args, composeServiceNames()...)

	// The compose files live under <repo>/container/docker, not the project
	// root returned by findProjectRoot; running there avoids "no configuration
	// file provided".
	// #nosec G204 -- executable is restricted to the allowlist above; args come
	// from fixed literals or explicitly configured environment variables.
	cmd := exec.Command(baseCommand[0], args...)
	cmd.Dir = filepath.Join(projectRoot, "container", "docker")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to start PostgreSQL/Valkey with docker compose: %w: %s", err, strings.TrimSpace(string(output)))
	}

	return nil
}

func isWindows() bool {
	return os.PathSeparator == '\\'
}
