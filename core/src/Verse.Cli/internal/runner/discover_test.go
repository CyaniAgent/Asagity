package runner

import (
	"os/exec"
	"testing"
)

const dockerPSFixture = `{"Names":"asagity_postgres","Image":"postgres:19.0-alpine3.24","State":"running","Labels":"com.docker.compose.project=asagity,com.docker.compose.service=postgres","Ports":"127.0.0.1:5432->5432/tcp"}
{"Names":"old-db","Image":"postgres:16-alpine","State":"exited","Labels":"","Ports":""}
{"Names":"1Panel-postgresql-Ab1","Image":"postgres:17-alpine","State":"running","Labels":"createdBy=1Panel","Ports":"127.0.0.1:5433->5432/tcp"}
`

const podmanPSFixture = `[{"Name":"asagity_valkey","Image":"docker.io/valkey/valkey:9.2.1-alpine","State":"exited","Labels":{},"Ports":[{"host_ip":"127.0.0.1","host_port":6379,"container_port":6379}]},
{"Name":"cache","Image":"docker.io/library/redis:7-alpine","State":"running","Labels":{},"Ports":[{"host_port":6379,"container_port":6379}]}]`

func TestParseContainerList(t *testing.T) {
	docker, err := ParseContainerList([]byte(dockerPSFixture), "docker")
	if err != nil {
		t.Fatal(err)
	}
	if len(docker) != 3 {
		t.Fatalf("docker candidates = %d, want 3", len(docker))
	}
	if docker[0].Name != "asagity_postgres" || !docker[0].running() ||
		docker[0].Labels["com.docker.compose.service"] != "postgres" ||
		len(docker[0].HostPorts) != 1 || docker[0].HostPorts[0] != 5432 {
		t.Errorf("docker[0] = %+v", docker[0])
	}
	podman, err := ParseContainerList([]byte(podmanPSFixture), "podman")
	if err != nil {
		t.Fatal(err)
	}
	if len(podman) != 2 || podman[0].Name != "asagity_valkey" || podman[0].State != "exited" ||
		len(podman[0].HostPorts) != 1 || podman[0].HostPorts[0] != 6379 {
		t.Errorf("podman[0] = %+v", podman[0])
	}
}

func TestClassifyContainers(t *testing.T) {
	docker, _ := ParseContainerList([]byte(dockerPSFixture), "docker")
	podman, _ := ParseContainerList([]byte(podmanPSFixture), "podman")
	all := append(append([]ContainerCandidate{}, docker...), podman...)

	cases := []struct {
		svc     string
		action  string
		name    string
		foreign bool
	}{
		{"postgres", "reuse", "asagity_postgres", false},
		{"valkey", "start", "asagity_valkey", false},
	}
	for _, c := range cases {
		res := classifyContainers(all, c.svc, "asagity")
		if res.Action != c.action || res.Name != c.name || res.Foreign != c.foreign {
			t.Errorf("classify(%s) = %+v, want %s/%s foreign=%v", c.svc, res, c.action, c.name, c.foreign)
		}
	}

	// Foreign-only postgres (custom host port => not a candidate for 5432).
	res := classifyContainers([]ContainerCandidate{docker[2]}, "postgres", "asagity")
	if res.Action != "create" {
		t.Errorf("foreign on alternate port = %+v, want create", res)
	}
	// Foreign redis on the valkey port counts as a foreign candidate.
	res = classifyContainers([]ContainerCandidate{podman[1]}, "valkey", "asagity")
	if res.Action != "reuse" || !res.Foreign {
		t.Errorf("foreign redis = %+v, want reuse/foreign", res)
	}
	// Nothing at all -> create.
	res = classifyContainers(nil, "postgres", "asagity")
	if res.Action != "create" {
		t.Errorf("empty = %+v, want create", res)
	}
}

// TestDiscoverLiveDocker is a smoke test against the real docker CLI; it
// skips gracefully where Docker (or its daemon) is unavailable, e.g. CI.
func TestDiscoverLiveDocker(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not installed")
	}
	if !dockerOK() {
		t.Skip("docker daemon unavailable")
	}
	cands, err := ListContainers("docker")
	if err != nil {
		t.Fatalf("ListContainers: %v", err)
	}
	t.Logf("docker candidates: %+v", cands)
	_ = classifyContainers(cands, "postgres", "asagity")
}

// TestDiscoverLivePodman mirrors the Docker smoke test for Podman.
func TestDiscoverLivePodman(t *testing.T) {
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman not installed")
	}
	cands, err := ListContainers("podman")
	if err != nil {
		t.Skipf("podman unavailable: %v", err)
	}
	t.Logf("podman candidates: %+v", cands)
	res := classifyContainers(cands, "postgres", "asagity")
	t.Logf("postgres resolution: %+v", res)
}
