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
	// cross-process event bridge. Nil in lite mode.
	Valkey valkey.Client
	// Cache is the KV store services use. Production wraps Valkey;
	// lite mode uses the in-process memory cache.
	Cache cache.Cache
	// Mode records which runtime mode opened these clients.
	Mode mode.Mode
}

func Open(cfg config.Config) (*Clients, error) {
	return OpenWithMode(cfg, mode.Production)
}

// OpenWithMode opens the PostgreSQL + Valkey stack for md (production or dev).
// Dev seeds the fixed lite developer account so local logins work like lite.
func OpenWithMode(cfg config.Config, md mode.Mode) (*Clients, error) {
	if err := ensureServices(cfg, md); err != nil {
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

	spec := ProductionAdministrator
	if md == mode.Dev {
		spec = LiteDeveloper
	}
	created, err := SeedAdministrator(db, spec)
	if err != nil {
		return nil, err
	}
	if created {
		log.Printf("[db] seeded administrator account: %s (email: %s, group: %s) — see startup banner for one-time credential",
			spec.Username, spec.Email, AdministratorGroupName)
	}

	return &Clients{DB: db, Valkey: vk, Cache: cache.NewValkeyCache(adapter), Mode: md}, nil
}

func ensureServices(cfg config.Config, md mode.Mode) error {
	// Cold containers (dev tmpfs especially) accept TCP connections on the
	// temporary init server before the real server is ready, and the final
	// server needs a few more seconds after that. Give the probes a grace
	// window instead of declaring a warming-up service unusable (which used
	// to funnel cold dev starts into the interactive auto-install script).
	pgHost0, pgPort0 := normalizeHostPort(cfg.DBHost, cfg.DBPort)
	redisHost0, redisPort0 := splitRedisAddr(cfg.RedisAddr)
	deadline := time.Now().Add(20 * time.Second)
	var pgErr, redisErr error
	for {
		pgErr = probePostgres(cfg)
		redisErr = probeRedis(cfg)
		if pgErr == nil && redisErr == nil {
			return nil
		}
		if time.Now().After(deadline) {
			break
		}
		if !isTCPPortBusy(pgHost0, pgPort0) && !isTCPPortBusy(redisHost0, redisPort0) {
			break // nothing is starting: provision right away below
		}
		time.Sleep(time.Second)
	}

	pgHost, pgPort := normalizeHostPort(cfg.DBHost, cfg.DBPort)
	redisHost, redisPort := splitRedisAddr(cfg.RedisAddr)

	pgPortBusy := pgErr != nil && isTCPPortBusy(pgHost, pgPort)
	redisPortBusy := redisErr != nil && isTCPPortBusy(redisHost, redisPort)
	if pgPortBusy || redisPortBusy {
		// A stopped container of ours may be the reason one side is down while
		// the other port stays busy: start it and give probes a second window
		// before declaring the existing service unusable.
		if startExistingDBContainers() {
			retryDeadline := time.Now().Add(20 * time.Second)
			for time.Now().Before(retryDeadline) {
				if probePostgres(cfg) == nil && probeRedis(cfg) == nil {
					return nil
				}
				time.Sleep(time.Second)
			}
		}
		scriptHint := "scripts/container/initDatabase.sh"
		if isWindows() {
			scriptHint = "scripts/container/initDatabase.ps1"
		}

		return fmt.Errorf(
			"detected an existing service on the configured database ports, but Asagity could not use it: postgres=%v redis=%v; align its credentials with `versetool db install panel|manual`, configure alternate project ports with %s, and then restart",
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

	if err := runComposeUp(projectRoot, composeCommand, md); err != nil {
		return err
	}

	provisionDeadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(provisionDeadline) {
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

// containerRuntimes is the fixed allowlist of container CLIs the self-healing
// path may launch. It must never be populated from environment or network input.
var containerRuntimes = []string{"docker", "podman"}

// isValidComposePrefix reports whether s is a safe compose project prefix:
// 1-63 chars, starting with a letter or digit, followed only by letters,
// digits, '_' or '-'. Anything else (spaces, shell metacharacters, a leading
// '-') is rejected so the value is inert as an argv element and as a name.
func isValidComposePrefix(s string) bool {
	if len(s) == 0 || len(s) > 63 {
		return false
	}
	for i, r := range s {
		alnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if i == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if !alnum && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// composeProjectName mirrors the ASAGITY_COMPOSE_PREFIX used by compose files
// for container and volume names, so self-healing starts resources under the
// same project rather than the compose file's directory name. An invalid
// prefix is ignored (with a warning) and the default project is used.
func composeProjectName() string {
	if raw := strings.TrimSpace(os.Getenv("ASAGITY_COMPOSE_PREFIX")); raw != "" {
		if isValidComposePrefix(raw) {
			return raw
		}
		log.Printf("[database] WARNING: ignoring invalid ASAGITY_COMPOSE_PREFIX (want 1-63 chars: [A-Za-z0-9][A-Za-z0-9_-]*)")
	}
	return "asagity"
}

// startExistingDBContainers starts stopped Asagity database containers found
// via docker/podman ps (fixed names from the compose files / native installs).
// It reports whether anything was started. Foreign containers are never
// touched here; the caller only re-probes afterwards.
func startExistingDBContainers() bool {
	prefix := composeProjectName()
	started := false
	for _, svc := range []string{"postgres", "valkey"} {
		name := prefix + "_" + svc
		for _, rt := range containerRuntimes {
			// #nosec G204 -- rt comes only from the fixed containerRuntimes allowlist; name is a validated prefix + fixed service name. No shell is involved.
			if exec.Command(rt, "container", "exists", name).Run() != nil {
				continue
			}
			running := false
			// #nosec G204 -- rt comes only from the fixed containerRuntimes allowlist; name is a validated prefix + fixed service name. No shell is involved.
			if out, err := exec.Command(rt, "inspect", "-f", "{{.State.Running}}", name).Output(); err == nil {
				running = strings.TrimSpace(string(out)) == "true"
			}
			if !running {
				// #nosec G204 -- rt comes only from the fixed containerRuntimes allowlist; name is a validated prefix + fixed service name. No shell is involved.
				if exec.Command(rt, "start", name).Run() == nil {
					started = true
				}
			}
			break // found on this runtime; do not look further
		}
	}
	return started
}

func runComposeUp(projectRoot string, baseCommand []string, md mode.Mode) error {
	if len(baseCommand) == 0 {
		return errors.New("compose command is empty")
	}
	// Only the fixed binary returned by detectComposeCommand is allowed, to
	// avoid arbitrary command execution (gosec G204).
	if baseCommand[0] != "docker" {
		return fmt.Errorf("unsupported compose command: %q", baseCommand[0])
	}
	args := append([]string{}, baseCommand[1:]...)
	args = append(args, "-p", composeProjectName())
	if md == mode.Dev {
		// Dev self-healing must use the disposable tmpfs variant, not the
		// persistent production file.
		args = append(args, "-f", "docker-compose-dev-db.yaml")
	}
	// --wait blocks until the healthchecks pass, so the probe loop below does
	// not race a still-initializing server.
	args = append(args, "up", "-d", "--wait", "--wait-timeout", "180")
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
