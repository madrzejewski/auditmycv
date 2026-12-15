package dockerguard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"atscan/internal/runnerapi"
)

// Only these fields ever reach Docker. The CLI includes additional empty
// defaults depending on its version. They are discarded, not forwarded.
type sandboxConfig struct {
	User, Image                                                   string
	AttachStdin, AttachStdout, AttachStderr, OpenStdin, StdinOnce bool
	Env                                                           []string
	Labels                                                        map[string]string
	StopTimeout                                                   int
	HostConfig                                                    sandboxHost
}

type ulimit struct {
	Name       string
	Soft, Hard int64
}

type sandboxHost struct {
	Runtime                                 string `json:",omitempty"`
	NetworkMode, IpcMode                    string
	ReadonlyRootfs, AutoRemove              bool
	CapDrop, SecurityOpt                    []string
	LogConfig                               struct{ Type string }
	Tmpfs                                   map[string]string
	Memory, MemorySwap, NanoCpus, PidsLimit int64
	Ulimits                                 []ulimit
}

func (p Policy) createBody(body []byte) ([]byte, error) {
	var config, host map[string]json.RawMessage
	if !json.Valid(body) {
		return nil, errors.New("invalid create JSON")
	}
	if err := checkJSONValue(json.NewDecoder(bytes.NewReader(body))); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &config); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(config["HostConfig"], &host); err != nil {
		return nil, err
	}
	var image string
	if json.Unmarshal(config["Image"], &image) != nil || !slices.Contains(p.Images, image) {
		return nil, errors.New("image not allowed")
	}
	var memory int64
	if json.Unmarshal(host["Memory"], &memory) != nil || memory <= 0 || memory > p.MemoryBytes {
		return nil, errors.New("memory outside sandbox budget")
	}
	var env []string
	if json.Unmarshal(config["Env"], &env) != nil || len(env) != 2 {
		return nil, errors.New("expected page and text limits")
	}
	seen := map[string]bool{}
	for _, pair := range env {
		k, v, ok := strings.Cut(pair, "=")
		maxValue := map[string]int{"ATSCAN_MAX_PAGES": runnerapi.MaxPages, "ATSCAN_MAX_CHARS": runnerapi.MaxChars}[k]
		n, err := strconv.Atoi(v)
		if !ok || seen[k] || err != nil || n <= 0 || n > maxValue || strconv.Itoa(n) != v {
			return nil, errors.New("invalid analyzer limits")
		}
		seen[k] = true
	}
	c := sandboxConfig{User: "65534:65534", Image: image, Env: env, Labels: map[string]string{SandboxLabel: "1"},
		AttachStdin: true, AttachStdout: true, AttachStderr: true, OpenStdin: true, StdinOnce: true, StopTimeout: 1,
		HostConfig: sandboxHost{Runtime: p.Runtime, NetworkMode: "none", IpcMode: "none", ReadonlyRootfs: true, AutoRemove: true,
			CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges:true"},
			Tmpfs: map[string]string{"/tmp": "rw,noexec,nosuid,nodev,size=64m"}, Memory: memory, MemorySwap: memory,
			NanoCpus: 1_000_000_000, PidsLimit: 64,
			Ulimits: []ulimit{{"core", 0, 0}, {"fsize", 67108864, 67108864}, {"nofile", 256, 256}}}}
	c.HostConfig.LogConfig.Type = "none"

	profile, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var expected, expectedHost map[string]json.RawMessage
	_ = json.Unmarshal(profile, &expected)
	_ = json.Unmarshal(expected["HostConfig"], &expectedHost)
	delete(expected, "HostConfig")
	delete(config, "HostConfig")
	if network, ok := config["NetworkingConfig"]; ok {
		if err := checkNetworking(network); err != nil {
			return nil, err
		}
		delete(config, "NetworkingConfig")
	}
	if err := checkFields(config, expected); err != nil {
		return nil, err
	}
	// The CLI's order for --ulimit is unspecified.
	var limits []ulimit
	if json.Unmarshal(host["Ulimits"], &limits) != nil {
		return nil, errors.New("invalid ulimits")
	}
	slices.SortFunc(limits, func(a, b ulimit) int { return strings.Compare(a.Name, b.Name) })
	if !slices.Equal(limits, c.HostConfig.Ulimits) {
		return nil, errors.New("invalid ulimits")
	}
	delete(host, "Ulimits")
	delete(expectedHost, "Ulimits")
	// These are Docker CLI defaults. Drop them from the daemon request.
	for k, values := range map[string][]string{
		"ConsoleSize":      {"[0,0]"},
		"MemorySwappiness": {"-1", "null"},
		"RestartPolicy":    {`{"Name":"no","MaximumRetryCount":0}`, `{"Name":"","MaximumRetryCount":0}`, `{"Name":"no"}`},
		"CgroupnsMode":     {`"private"`, `""`},
		"MaskedPaths":      {"null"}, "ReadonlyPaths": {"null"},
	} {
		if val, ok := host[k]; ok {
			accepted := false
			for _, value := range values {
				if jsonEqual(val, []byte(value)) {
					accepted = true
					break
				}
			}
			if !accepted {
				return nil, fmt.Errorf("invalid %s", k)
			}
			delete(host, k)
		}
	}
	if jsonEqual(host["LogConfig"], []byte(`{"Type":"none","Config":{}}`)) ||
		jsonEqual(host["LogConfig"], []byte(`{"Type":"none","Config":null}`)) {
		host["LogConfig"] = expectedHost["LogConfig"]
	}
	if err := checkFields(host, expectedHost); err != nil {
		return nil, err
	}
	return profile, nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	left, right := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	left.UseNumber()
	right.UseNumber()
	return left.Decode(&x) == nil && right.Decode(&y) == nil && reflect.DeepEqual(x, y)
}

func checkFields(got, expected map[string]json.RawMessage) error {
	for k, value := range expected {
		if !jsonEqual(got[k], value) {
			return fmt.Errorf("unexpected or missing %s", k)
		}
	}
	for k, value := range got {
		if _, ok := expected[k]; !ok && !isEmpty(value) {
			return fmt.Errorf("unexpected %s", k)
		}
	}
	return nil
}

func checkNetworking(v json.RawMessage) error {
	if isEmpty(v) {
		return nil
	}
	var n map[string]json.RawMessage
	if err := json.Unmarshal(v, &n); err != nil {
		return err
	}
	for k, raw := range n {
		if k != "EndpointsConfig" {
			if !isEmpty(raw) {
				return fmt.Errorf("%s not allowed", k)
			}
			continue
		}
		var eps map[string]json.RawMessage
		if json.Unmarshal(raw, &eps) != nil {
			return errors.New("bad EndpointsConfig")
		}
		for name := range eps {
			if name != "none" {
				return fmt.Errorf("network %q not allowed", name)
			}
		}
	}
	return nil
}

// Reject duplicate field names (including case variants) at every depth.
func checkJSONValue(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return nil
	}
	var seen map[string]bool
	if t == json.Delim('{') {
		seen = make(map[string]bool)
	}
	for dec.More() {
		if seen != nil {
			t, err := dec.Token()
			if err != nil {
				return err
			}
			k := strings.ToLower(t.(string))
			if seen[k] {
				return fmt.Errorf("duplicate field %q", k)
			}
			seen[k] = true
		}
		if err := checkJSONValue(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

// isEmpty: null, false, 0, "", [] or {}.
func isEmpty(v json.RawMessage) bool {
	switch string(bytes.TrimSpace(v)) {
	case "null", "false", "0", `""`, "[]", "{}":
		return true
	}
	return false
}
