package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Cli/internal/mode"
)

// ContainerCandidate is one existing database-like container found via
// `docker ps` / `podman ps`.
type ContainerCandidate struct {
	Runtime   string // docker | podman
	Name      string
	Image     string
	State     string // running | exited | created | paused | dead | restarting | unknown
	Labels    map[string]string
	HostPorts []int
}

func (c ContainerCandidate) running() bool { return c.State == "running" }

// rawContainer tolerates both Docker (newline JSON, string Names/Labels/Ports)
// and Podman (JSON array, []Names, map Labels, structured Ports) shapes.
type rawContainer struct {
	Names  json.RawMessage `json:"Names"`
	Name   string          `json:"Name"`
	Image  string          `json:"Image"`
	State  string          `json:"State"`
	Status string          `json:"Status"`
	Labels json.RawMessage `json:"Labels"`
	Ports  json.RawMessage `json:"Ports"`
}

var hostPortRe = regexp.MustCompile(`:(\d+)->`)

func parseRawContainer(raw []byte) (ContainerCandidate, error) {
	var rc rawContainer
	if err := json.Unmarshal(raw, &rc); err != nil {
		return ContainerCandidate{}, err
	}
	c := ContainerCandidate{Image: rc.Image, Labels: map[string]string{}}
	// Name: podman uses Name string; docker uses Names string (maybe "/name").
	if rc.Name != "" {
		c.Name = strings.TrimPrefix(rc.Name, "/")
	} else if len(rc.Names) > 0 {
		var single string
		if err := json.Unmarshal(rc.Names, &single); err == nil {
			c.Name = strings.TrimPrefix(single, "/")
		} else {
			var many []string
			if err := json.Unmarshal(rc.Names, &many); err == nil && len(many) > 0 {
				c.Name = strings.TrimPrefix(many[0], "/")
			}
		}
	}
	st := strings.ToLower(strings.TrimSpace(rc.State))
	if st == "" {
		lower := strings.ToLower(rc.Status)
		switch {
		case strings.HasPrefix(lower, "up"), strings.Contains(lower, "running"):
			st = "running"
		case strings.HasPrefix(lower, "exited"):
			st = "exited"
		case strings.HasPrefix(lower, "created"):
			st = "created"
		case strings.HasPrefix(lower, "paused"):
			st = "paused"
		default:
			st = "unknown"
		}
	}
	c.State = st
	// Labels: map (podman) or "k=v,k2=v2" string (docker).
	if len(rc.Labels) > 0 {
		var asMap map[string]string
		if err := json.Unmarshal(rc.Labels, &asMap); err == nil {
			c.Labels = asMap
		} else {
			var asStr string
			if err := json.Unmarshal(rc.Labels, &asStr); err == nil {
				for _, pair := range strings.Split(asStr, ",") {
					if k, v, ok := strings.Cut(pair, "="); ok {
						c.Labels[strings.TrimSpace(k)] = strings.TrimSpace(v)
					}
				}
			}
		}
	}
	// Ports: docker string "127.0.0.1:5432->5432/tcp"; podman structured list.
	if len(rc.Ports) > 0 {
		var asStr string
		if err := json.Unmarshal(rc.Ports, &asStr); err == nil {
			for _, m := range hostPortRe.FindAllStringSubmatch(asStr, -1) {
				if n, err := strconv.Atoi(m[1]); err == nil {
					c.HostPorts = append(c.HostPorts, n)
				}
			}
		} else {
			var asList []struct {
				HostPort int `json:"host_port"`
			}
			if err := json.Unmarshal(rc.Ports, &asList); err == nil {
				for _, p := range asList {
					if p.HostPort > 0 {
						c.HostPorts = append(c.HostPorts, p.HostPort)
					}
				}
			}
		}
	}
	return c, nil
}

// ParseContainerList parses `ps -a --format json` output from either runtime.
func ParseContainerList(data []byte, runtime string) ([]ContainerCandidate, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	var out []ContainerCandidate
	if strings.HasPrefix(trimmed, "[") {
		var raws []json.RawMessage
		if err := json.Unmarshal(data, &raws); err != nil {
			return nil, err
		}
		for _, raw := range raws {
			c, err := parseRawContainer(raw)
			if err != nil {
				continue
			}
			c.Runtime = runtime
			out = append(out, c)
		}
		return out, nil
	}
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		c, err := parseRawContainer([]byte(line))
		if err != nil {
			continue
		}
		c.Runtime = runtime
		out = append(out, c)
	}
	return out, nil
}

// ListContainers enumerates existing containers for one runtime.
func ListContainers(runtime string) ([]ContainerCandidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, runtime, "ps", "-a", "--format", "json").Output()
	if err != nil {
		return nil, err
	}
	return ParseContainerList(out, runtime)
}

func collectContainers() []ContainerCandidate {
	return (&Runner{}).collectContainersOrdered()
}

// collectContainersOrdered enumerates containers in DB_RUNTIME preference
// order (docker before podman for docker/auto, reversed for podman).
func (r *Runner) collectContainersOrdered() []ContainerCandidate {
	var out []ContainerCandidate
	for _, rt := range OrderedRuntimes(r.RuntimePreference()) {
		if !lookPath(rt) {
			continue
		}
		if rt == "docker" && !dockerOK() {
			continue
		}
		cands, err := ListContainers(rt)
		if err == nil {
			out = append(out, cands...)
		}
	}
	return out
}

// Resolution is the classifier's decision for one database service.
type Resolution struct {
	Action  string // reuse | start | create | conflict
	Runtime string
	Name    string
	Foreign bool
	Reason  string
}

func imageHas(image, needle string) bool {
	base := image
	if i := strings.IndexAny(base, ":@"); i >= 0 {
		base = base[:i]
	}
	base = base[strings.LastIndex(base, "/")+1:]
	return strings.Contains(base, needle)
}

func expectedPort(svc string) int {
	if svc == "valkey" {
		return 6379
	}
	return 5432
}

// classifyContainers ranks candidates: our compose labels > our fixed name >
// image+port fallback. Running beats stopped within a tier.
func classifyContainers(cands []ContainerCandidate, svc, prefix string) Resolution {
	ourName := prefix + "_" + svc
	type tiered struct {
		c     ContainerCandidate
		tier  int
		score int
	}
	var matches []tiered
	for _, c := range cands {
		tier := -1
		switch {
		case c.Labels["com.docker.compose.service"] == svc &&
			c.Labels["com.docker.compose.project"] == prefix:
			tier = 0
		case c.Labels["io.podman.compose.service"] == svc:
			// podman-compose labels carry the compose file's project ("podman"
			// by directory), so the project-label check above misses them.
			tier = 0
		case c.Name == ourName:
			tier = 1
		case imageMatchesPort(c, svc):
			tier = 2
		}
		if tier < 0 {
			continue
		}
		score := tier * 10
		if !c.running() {
			score += 5
		}
		matches = append(matches, tiered{c: c, tier: tier, score: score})
	}
	if len(matches) == 0 {
		return Resolution{Action: "create", Reason: "no existing container"}
	}
	best := matches[0]
	for _, m := range matches[1:] {
		if m.score < best.score {
			best = m
		}
	}
	c := best.c
	foreign := best.tier == 2
	switch {
	case c.running():
		return Resolution{Action: "reuse", Runtime: c.Runtime, Name: c.Name, Foreign: foreign,
			Reason: "already running"}
	case best.tier < 2:
		return Resolution{Action: "start", Runtime: c.Runtime, Name: c.Name, Foreign: false,
			Reason: "ours, stopped"}
	default:
		// Stopped foreign container: do not adopt it; create ours alongside.
		return Resolution{Action: "create", Reason: "only a stopped foreign container exists"}
	}
}

func imageMatchesPort(c ContainerCandidate, svc string) bool {
	port := expectedPort(svc)
	hasPort := false
	for _, p := range c.HostPorts {
		if p == port {
			hasPort = true
		}
	}
	if !hasPort {
		return false
	}
	if svc == "valkey" {
		return imageHas(c.Image, "valkey") || imageHas(c.Image, "redis")
	}
	return imageHas(c.Image, "postgres")
}

func (r *Runner) dbPortFor(svc string) int {
	if svc == "valkey" {
		if v := r.cfg.Env["VALKEY_PORT"]; v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
		return 6379
	}
	if v := r.cfg.Env["DB_PORT"]; v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 5432
}

func (r *Runner) dbCredsFor(svc string) DBConfig {
	cfg := DefaultDBConfig()
	if v := r.cfg.Env["DB_HOST"]; v != "" {
		cfg.Host = v
	}
	if n := r.dbPortFor(svc); n > 0 {
		cfg.Port = n
	}
	cfg.ValkeyPort = r.dbPortFor("valkey")
	if v := r.cfg.Env["DB_USER"]; v != "" {
		cfg.User = v
	}
	if v := r.cfg.Env["DB_NAME"]; v != "" {
		cfg.Name = v
	}
	cfg.Password = r.cfg.Env["DB_PASSWORD"]
	cfg.ValkeyPassword = firstEnv(r.cfg.Env, "VALKEY_PASSWORD", "REDIS_PASSWORD")
	return cfg
}

func firstEnv(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

// probeContainerCreds verifies credentials against a running container via
// in-container clients (real TCP auth). checked=false means the probe could
// not run (fall back to TCP-only judgement by the caller).
func probeContainerCreds(runtime, name, svc string, cfg DBConfig) (ok, checked bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch svc {
	case "postgres":
		cmd = exec.CommandContext(ctx, runtime, "exec", "-e", "PGPASSWORD="+cfg.Password, name,
			"psql", "-h", "127.0.0.1", "-p", strconv.Itoa(cfg.Port),
			"-U", cfg.User, "-d", cfg.Name, "-tAc", "SELECT 1")
	case "valkey":
		args := []string{"exec", name, "valkey-cli"}
		if cfg.ValkeyPassword != "" {
			args = append(args, "-a", cfg.ValkeyPassword)
		}
		args = append(args, "ping")
		cmd = exec.CommandContext(ctx, runtime, args...)
	default:
		return false, false
	}
	out, err := cmd.Output()
	if err != nil {
		// Tool missing inside the container vs auth failure look alike here;
		// treat output mentioning PONG/1 as success, everything else unchecked
		// only when the client binary itself was absent.
		if strings.Contains(string(out), "PONG") {
			return true, true
		}
		if exitErr, isExit := err.(*exec.ExitError); isExit && len(exitErr.Stderr) > 0 {
			return false, true
		}
		return false, false
	}
	return true, true
}

// resolveDatabaseService ensures one database service (postgres|valkey):
// reuse ours, start ours, adopt a credential-matching foreign instance, or
// create via compose. Foreign credential mismatches are a hard error with
// guidance; foreign containers are never stopped, removed or recreated.
func (r *Runner) resolveDatabaseService(svc string, md mode.Mode) error {
	res := classifyContainers(r.collectContainersOrdered(), svc, r.composeProjectName())
	display := DisplayName(svcToKey(svc))
	cfg := r.dbCredsFor(svc)
	switch res.Action {
	case "reuse", "start":
		if res.Action == "start" {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, res.Runtime, "start", res.Name)
			cmd.Stdout = nil
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("start existing %s container %s (%s): %v: %s", svc, res.Name, res.Runtime, err, strings.TrimSpace(string(out)))
			}
		}
		if err := waitTCP(cfg.Host, r.dbPortFor(svc), 30*time.Second); err != nil {
			return fmt.Errorf("existing %s container %s (%s) did not become ready: %w", svc, res.Name, res.Runtime, err)
		}
		if ok, checked := probeContainerCreds(res.Runtime, res.Name, svc, cfg); checked && !ok {
			if res.Foreign {
				return fmt.Errorf("existing %s container %s (%s) is running but credentials do not match .env; align them with `versetool db install panel|manual` and retry (the container was left untouched)", svc, res.Name, res.Runtime)
			}
			// Ours with stale credentials: recreate through compose so env applies.
			fmt.Printf("[WARN] %s: existing container %s rejects .env credentials; recreating via compose\n", display, res.Name)
			return r.composeUpMode(svc, md)
		}
		origin := res.Runtime
		if res.Foreign {
			origin += " (foreign instance, reused)"
		}
		fmt.Printf("[OK] %s: reusing existing container %s (%s)\n", display, res.Name, origin)
		r.recordContainerPID(svc, res.Runtime, res.Name)
		return nil
	case "conflict":
		return fmt.Errorf("existing %s container %s (%s) conflicts with .env; align credentials with `versetool db install panel|manual` (left untouched)", svc, res.Name, res.Runtime)
	default: // create
		if err := r.composeUpMode(svc, md); err != nil {
			return err
		}
		if again := classifyContainers(r.collectContainersOrdered(), svc, r.composeProjectName()); again.Name != "" {
			r.recordContainerPID(svc, again.Runtime, again.Name)
		}
		return nil
	}
}

func svcToKey(svc string) string {
	if svc == "postgres" {
		return DB
	}
	return CacheDB
}
