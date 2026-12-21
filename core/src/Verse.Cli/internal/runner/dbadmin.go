package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/process"
)

// Runtime preference values for DB_RUNTIME (.env). The default when unset is
// auto: probe docker, then podman, then host-package presence per operation.
const (
	DBRuntimeDocker  = "docker"
	DBRuntimePodman  = "podman"
	DBRuntimePackage = "package"
	DBRuntimeAuto    = "auto"
)

// NormalizeDBRuntime resolves a token to a canonical runtime preference.
func NormalizeDBRuntime(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case DBRuntimeDocker:
		return DBRuntimeDocker, true
	case DBRuntimePodman:
		return DBRuntimePodman, true
	case DBRuntimePackage, "pkg":
		return DBRuntimePackage, true
	case DBRuntimeAuto, "":
		return DBRuntimeAuto, true
	}
	return "", false
}

// RuntimePreference returns the configured DB_RUNTIME (default auto).
func (r *Runner) RuntimePreference() string {
	if r == nil || r.cfg == nil {
		return DBRuntimeAuto
	}
	v, ok := NormalizeDBRuntime(r.cfg.Env["DB_RUNTIME"])
	if !ok {
		return DBRuntimeAuto
	}
	return v
}

// OrderedRuntimes lists container runtimes in preference order for the given
// preference. "package" contributes no container runtime.
func OrderedRuntimes(pref string) []string {
	switch pref {
	case DBRuntimePodman:
		return []string{"podman", "docker"}
	case DBRuntimePackage:
		return nil
	default: // docker, auto
		return []string{"docker", "podman"}
	}
}

// ParseDBTargets parses the optional [all|db|cache-db|valkey] selectors used
// by /db start|stop. It returns canonical service keys in start order.
func ParseDBTargets(args []string) ([]string, bool) {
	if len(args) == 0 {
		return []string{DB, CacheDB}, true
	}
	if len(args) > 1 {
		return nil, false
	}
	if key, ok := Normalize(args[0]); ok {
		switch key {
		case AllServices:
			return []string{DB, CacheDB}, true
		case DB, CacheDB:
			return []string{key}, true
		}
	}
	return nil, false
}

// SetEnvValue updates one KEY=VALUE line in an .env file, preserving all
// other lines and comments (appending when the key is absent).
func SetEnvValue(path, key, value string) error {
	data, _ := os.ReadFile(path)
	entry := key + "=" + value
	found := false
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, key+"=") {
			lines = append(lines, entry)
			found = true
			continue
		}
		lines = append(lines, line)
	}
	if !found {
		lines = append(lines, entry)
	}
	content := strings.Join(lines, "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---------- pid recording (diagnostics + status fast path) ----------

var ssPIDRe = regexp.MustCompile(`pid=(\d+)`)

// ContainerPID returns the host pid of a container's init process (0 when
// unknown, e.g. the container is stopped).
func ContainerPID(runtimeName, container string) int {
	out, err := exec.Command(runtimeName, "inspect", "-f", "{{.State.Pid}}", container).Output()
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// PortListenerPID best-effort finds the pid listening on a TCP port via ss.
func PortListenerPID(port int) int {
	out, err := exec.Command("ss", "-ltnp").Output()
	if err != nil {
		return 0
	}
	suffix := ":" + strconv.Itoa(port) + " "
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, suffix) {
			continue
		}
		if m := ssPIDRe.FindStringSubmatch(line); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return n
			}
		}
	}
	return 0
}

// pidLooksLikeDB guards pid-file reuse against pid recycling: the recorded
// pid must still look like the database process (Linux /proc cmdline).
func pidLooksLikeDB(pid int, key string) bool {
	if pid <= 0 {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	cmdline := strings.ReplaceAll(string(data), "\x00", " ")
	switch key {
	case DB:
		return strings.Contains(cmdline, "postgres")
	case CacheDB:
		return strings.Contains(cmdline, "valkey-server") || strings.Contains(cmdline, "redis-server")
	}
	return false
}

// DBPID returns the validated recorded pid for a database service key.
func (r *Runner) DBPID(key string) int {
	pid := r.proc.PidOf(key)
	if pid == 0 || !pidLooksLikeDB(pid, key) {
		return 0
	}
	return pid
}

func (r *Runner) recordContainerPID(svc, runtimeName, container string) {
	if runtimeName == "" || container == "" {
		return
	}
	if pid := ContainerPID(runtimeName, container); pid > 0 {
		_ = r.proc.WritePID(svcToKey(svc), pid)
	}
}

func (r *Runner) recordListenerPID(svc string, port int) {
	if pid := PortListenerPID(port); pid > 0 && pidLooksLikeDB(pid, svcToKey(svc)) {
		_ = r.proc.WritePID(svcToKey(svc), pid)
	}
}

// ---------- start/stop services (discovery-driven) ----------

// StartDBService ensures one database service (canonical key db|cache-db)
// is running: reuse/start existing, or create via compose.
func (r *Runner) StartDBService(key string, md mode.Mode) error {
	return r.resolveDatabaseService(ComposeService(key), md)
}

// StopDBService stops one of our database containers (canonical key
// db|cache-db) identified through discovery. Foreign instances and
// non-container listeners are reported but never touched.
func (r *Runner) StopDBService(key string) error {
	return r.stopDatabaseService(ComposeService(key))
}

func (r *Runner) stopDatabaseService(svc string) error {
	key := svcToKey(svc)
	display := DisplayName(key)
	cfg := r.dbCredsFor(svc)
	port := r.dbPortFor(svc)
	res := classifyContainers(r.collectContainersOrdered(), svc, r.composeProjectName())

	if res.Action == "reuse" || res.Action == "start" {
		if res.Foreign && res.Action == "reuse" {
			// Foreign and running: report only, never stop it.
			if pid := ContainerPID(res.Runtime, res.Name); pid > 0 {
				_ = r.proc.WritePID(key, pid)
			}
			fmt.Printf("[WARN] %s: container %s (%s) is not managed by Asagity; left running\n", display, res.Name, res.Runtime)
			return nil
		}
		if res.Action == "start" {
			// Ours but already stopped: nothing to do besides tidying the pid file.
			r.proc.ClearPID(key)
			fmt.Printf("[OK] %s: already stopped\n", display)
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, res.Runtime, "stop", res.Name)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("stop %s container %s (%s): %w", svc, res.Name, res.Runtime, err)
		}
		// Confirm the port is actually released before reporting success.
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if !portBusy(cfg.Host, port) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		r.proc.ClearPID(key)
		fmt.Printf("[OK] %s: stopped (port %d released)\n", display, port)
		return nil
	}

	// No candidate of ours: a busy port means something else owns it.
	if portBusy(cfg.Host, port) {
		r.recordListenerPID(svc, port)
		fmt.Printf("[WARN] %s: port %d is occupied by a non-Asagity process; left untouched\n", display, port)
		return nil
	}
	r.proc.ClearPID(key)
	fmt.Printf("[OK] %s: not running\n", display)
	return nil
}

func portBusy(host string, port int) bool {
	return process.PortOpen(host, strconv.Itoa(port), 500*time.Millisecond)
}
