package dockerguard

import (
	"encoding/json"
	"strings"
	"testing"
)

// A sandbox create body as the docker CLI sends it (fields trimmed).
const sandboxBody = `{
 "Hostname": "", "User": "65534:65534", "AttachStdin": true, "AttachStdout": true, "AttachStderr": true,
 "Tty": false, "OpenStdin": true, "StdinOnce": true, "Env": ["ATSCAN_MAX_PAGES=10","ATSCAN_MAX_CHARS=60000"], "Cmd": null,
 "Image": "reg.example/ns/atscan-analyzer:2.2.1", "Volumes": null, "WorkingDir": "", "Entrypoint": null,
 "Labels": {"org.atscan.sandbox": "1"}, "StopTimeout": 1,
 "HostConfig": {
  "Binds": null, "LogConfig": {"Type": "none", "Config": {}}, "NetworkMode": "none", "PortBindings": {},
  "RestartPolicy": {"Name": "no", "MaximumRetryCount": 0}, "AutoRemove": true, "CapAdd": null,
  "CapDrop": ["ALL"], "IpcMode": "none", "Privileged": false, "ReadonlyRootfs": true,
  "SecurityOpt": ["no-new-privileges:true"], "Tmpfs": {"/tmp": "rw,noexec,nosuid,nodev,size=64m"},
  "Runtime": "kata", "Memory": 536870912, "MemorySwap": 536870912, "NanoCpus": 1000000000,
  "PidsLimit": 64, "Ulimits": [{"Name": "nofile", "Hard": 256, "Soft": 256},{"Name":"core","Soft":0,"Hard":0},{"Name":"fsize","Soft":67108864,"Hard":67108864}], "MemorySwappiness": -1,
  "MaskedPaths": null, "ReadonlyPaths": null, "Devices": [], "ConsoleSize": [0, 0]
 },
 "NetworkingConfig": {"EndpointsConfig": {"none": {}}}
}`

var policy = Policy{Images: []string{"reg.example/ns/atscan-analyzer:2.2.1"}, Runtime: "kata", MemoryBytes: 512 << 20}

// with returns the sandbox body changed by f.
func with(t *testing.T, f func(c, h map[string]any)) []byte {
	t.Helper()
	var c map[string]any
	if err := json.Unmarshal([]byte(sandboxBody), &c); err != nil {
		t.Fatal(err)
	}
	f(c, c["HostConfig"].(map[string]any))
	b, _ := json.Marshal(c)
	return b
}

func TestSandboxAllowed(t *testing.T) {
	if _, err := policy.createBody([]byte(sandboxBody)); err != nil {
		t.Fatal(err)
	}
}

func TestEscapesRefused(t *testing.T) {
	cases := map[string]func(c, h map[string]any){
		"privileged":       func(_, h map[string]any) { h["Privileged"] = true },
		"privileged lower": func(_, h map[string]any) { h["privileged"] = true },
		"bind root":        func(_, h map[string]any) { h["Binds"] = []string{"/:/host"} },
		"mounts":           func(_, h map[string]any) { h["Mounts"] = []any{map[string]any{"Type": "bind", "Source": "/"}} },
		"docker socket":    func(_, h map[string]any) { h["Binds"] = []string{"/var/run/docker.sock:/s"} },
		"cap add":          func(_, h map[string]any) { h["CapAdd"] = []string{"SYS_ADMIN"} },
		"no cap drop":      func(_, h map[string]any) { delete(h, "CapDrop") },
		"host network":     func(_, h map[string]any) { h["NetworkMode"] = "host" },
		"host pid":         func(_, h map[string]any) { h["PidMode"] = "host" },
		"host ipc":         func(_, h map[string]any) { h["IpcMode"] = "host" },
		"host userns":      func(_, h map[string]any) { h["UsernsMode"] = "host" },
		"device":           func(_, h map[string]any) { h["Devices"] = []any{map[string]any{"PathOnHost": "/dev/kvm"}} },
		"gpu":              func(_, h map[string]any) { h["DeviceRequests"] = []any{map[string]any{"Count": -1}} },
		"unmask proc":      func(_, h map[string]any) { h["MaskedPaths"] = []string{} },
		"seccomp off":      func(_, h map[string]any) { h["SecurityOpt"] = []string{"seccomp=unconfined"} },
		"apparmor off":     func(_, h map[string]any) { h["SecurityOpt"] = []string{"no-new-privileges", "apparmor=unconfined"} },
		"no nnp":           func(_, h map[string]any) { delete(h, "SecurityOpt") },
		"writable root":    func(_, h map[string]any) { h["ReadonlyRootfs"] = false },
		"runc":             func(_, h map[string]any) { h["Runtime"] = "runc" },
		"no runtime":       func(_, h map[string]any) { delete(h, "Runtime") },
		"kata annotation": func(_, h map[string]any) {
			h["Annotations"] = map[string]string{"io.katacontainers.config.hypervisor.path": "/x"}
		},
		"sysctl":          func(_, h map[string]any) { h["Sysctls"] = map[string]string{"kernel.x": "1"} },
		"volumes from":    func(_, h map[string]any) { h["VolumesFrom"] = []string{"atscan-postgres"} },
		"cgroup parent":   func(_, h map[string]any) { h["CgroupParent"] = "/" },
		"no pids limit":   func(_, h map[string]any) { delete(h, "PidsLimit") },
		"no memory limit": func(_, h map[string]any) { h["Memory"] = 0 },
		"tmpfs elsewhere": func(_, h map[string]any) { h["Tmpfs"] = map[string]string{"/etc": ""} },
		"restart always":  func(_, h map[string]any) { h["RestartPolicy"] = map[string]any{"Name": "always"} },
		"logs kept":       func(_, h map[string]any) { h["LogConfig"] = map[string]any{"Type": "json-file"} },
		"published port": func(_, h map[string]any) {
			h["PortBindings"] = map[string]any{"80/tcp": []any{map[string]string{"HostPort": "80"}}}
		},
		"other image":      func(c, _ map[string]any) { c["Image"] = "docker.io/library/alpine" },
		"root user":        func(c, _ map[string]any) { c["User"] = "0:0" },
		"named user":       func(c, _ map[string]any) { c["User"] = "root" },
		"no user":          func(c, _ map[string]any) { delete(c, "User") },
		"entrypoint":       func(c, _ map[string]any) { c["Entrypoint"] = []string{"sh"} },
		"command":          func(c, _ map[string]any) { c["Cmd"] = []string{"sh", "-c", "id"} },
		"anonymous volume": func(c, _ map[string]any) { c["Volumes"] = map[string]any{"/data": map[string]any{}} },
		"no label":         func(c, _ map[string]any) { delete(c, "Labels") },
		"extra label":      func(c, _ map[string]any) { c["Labels"] = map[string]string{"org.atscan.sandbox": "1", "x": "y"} },
		"other network": func(c, _ map[string]any) {
			c["NetworkingConfig"] = map[string]any{"EndpointsConfig": map[string]any{"atscan": map[string]any{}}}
		},
		"image lower case": func(c, _ map[string]any) { c["image"] = "docker.io/library/alpine" },
		"hostconfig lower": func(c, _ map[string]any) { c["hostconfig"] = map[string]any{"Privileged": true} },
	}
	for name, f := range cases {
		if _, err := policy.createBody(with(t, f)); err == nil {
			t.Errorf("%s: allowed", name)
		}
	}
}

func TestDuplicateKeysRefused(t *testing.T) {
	b := strings.Replace(sandboxBody, `"Privileged": false`, `"Privileged": false, "Privileged": true`, 1)
	if _, err := policy.createBody([]byte(b)); err == nil {
		t.Fatal("duplicate key allowed")
	}
	b = strings.Replace(sandboxBody, `"NetworkMode": "none"`, `"NetworkMode": "none", "networkMode": "host"`, 1)
	if _, err := policy.createBody([]byte(b)); err == nil {
		t.Fatal("case-folded duplicate allowed")
	}
}

func TestCanonicalCreateProfile(t *testing.T) {
	body := with(t, func(c, h map[string]any) {
		c["UnusedClientDefault"] = nil
		h["readonlypaths"] = nil
	})
	// The test fixture includes the canonical ReadonlyPaths. A duplicate,
	// even an empty CLI default under another spelling, must be refused.
	if _, err := policy.createBody(body); err == nil {
		t.Fatal("duplicate field allowed")
	}
	body = with(t, func(c, h map[string]any) {
		c["UnusedClientDefault"] = nil
		delete(h, "ReadonlyPaths")
		h["readonlypaths"] = []string{}
	})
	canonical, err := policy.createBody(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"UnusedClientDefault", "readonlypaths", "MaskedPaths", "NetworkingConfig", "ConsoleSize"} {
		if strings.Contains(string(canonical), field) {
			t.Errorf("%s reached the daemon", field)
		}
	}
	var c sandboxConfig
	if err := json.Unmarshal(canonical, &c); err != nil {
		t.Fatal(err)
	}
	if c.User != "65534:65534" || c.HostConfig.Memory != 512<<20 || c.HostConfig.MemorySwap != c.HostConfig.Memory || !c.HostConfig.ReadonlyRootfs || c.HostConfig.NetworkMode != "none" {
		t.Fatal("unexpected canonical profile")
	}
}

func TestCreateBudgets(t *testing.T) {
	for name, change := range map[string]func(c, h map[string]any){
		"memory":      func(_, h map[string]any) { h["Memory"] = 2 << 30 },
		"swap":        func(_, h map[string]any) { h["MemorySwap"] = -1 },
		"cpu":         func(_, h map[string]any) { h["NanoCpus"] = 2_000_000_000 },
		"pids":        func(_, h map[string]any) { h["PidsLimit"] = 65 },
		"tmpfs":       func(_, h map[string]any) { h["Tmpfs"] = map[string]string{"/tmp": "rw,size=128m"} },
		"ulimits":     func(_, h map[string]any) { h["Ulimits"] = nil },
		"pages":       func(c, _ map[string]any) { c["Env"] = []string{"ATSCAN_MAX_PAGES=51", "ATSCAN_MAX_CHARS=60000"} },
		"text":        func(c, _ map[string]any) { c["Env"] = []string{"ATSCAN_MAX_PAGES=10", "ATSCAN_MAX_CHARS=2097153"} },
		"environment": func(c, _ map[string]any) { c["Env"] = []string{"ATSCAN_MAX_PAGES=10", "UNRELATED=one"} },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := policy.createBody(with(t, change)); err == nil {
				t.Fatal("outside budget")
			}
		})
	}
}
