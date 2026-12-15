package dockerguard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// The create body is checked as an allow list: a field is either checked
// below, or must be absent or empty. Field names are matched exactly, and
// Docker matches them without regard to case: "privileged" is not a checked
// name, so it must be empty too. A field added by a future Docker is
// refused until it is reviewed here.

// Free fields: any value (limits and plumbing that cannot widen access).
var freeConfig = []string{"Hostname", "Env", "AttachStdin", "AttachStdout", "AttachStderr",
	"OpenStdin", "StdinOnce", "StopTimeout", "StopSignal"}

var freeHost = []string{"Memory", "MemorySwap", "MemoryReservation", "NanoCpus", "CpuShares",
	"CpuPeriod", "CpuQuota", "Ulimits", "AutoRemove", "ConsoleSize", "OomScoreAdj", "MemorySwappiness"}

var reUser = regexp.MustCompile(`^[1-9][0-9]*:[1-9][0-9]*$`)

// Check returns why a /containers/create body is not a sandbox, or nil.
func (p Policy) Check(body []byte) error {
	var c map[string]json.RawMessage
	if err := strictDecode(body, &c); err != nil {
		return fmt.Errorf("body: %w", err)
	}
	host := map[string]json.RawMessage{}
	if raw, ok := c["HostConfig"]; ok && !isEmpty(raw) {
		if err := strictDecode(raw, &host); err != nil {
			return fmt.Errorf("HostConfig: %w", err)
		}
	}
	for k, v := range c {
		var err error
		switch k {
		case "HostConfig":
			continue
		case "Image":
			var img string
			if json.Unmarshal(v, &img) != nil || !slices.Contains(p.Images, img) {
				err = errors.New("image not allowed")
			}
		case "User":
			var u string
			if json.Unmarshal(v, &u) != nil || !reUser.MatchString(u) {
				err = errors.New("must be a numeric non-root uid:gid")
			}
		case "Labels":
			var l map[string]string
			if json.Unmarshal(v, &l) != nil || len(l) != 1 || l[SandboxLabel] != "1" {
				err = errors.New("only the sandbox label")
			}
		case "NetworkingConfig":
			err = checkNetworking(v)
		default:
			if !slices.Contains(freeConfig, k) && !isEmpty(v) {
				err = errors.New("not allowed")
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	if _, ok := c["Labels"]; !ok {
		return errors.New("Labels: the sandbox label is required")
	}
	if _, ok := c["User"]; !ok {
		return errors.New("User: required")
	}
	return p.checkHost(host)
}

func (p Policy) checkHost(h map[string]json.RawMessage) error {
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(h[k], &s)
		return s
	}
	if str("NetworkMode") != "none" {
		return errors.New("HostConfig.NetworkMode: must be none")
	}
	if str("Runtime") != p.Runtime {
		return fmt.Errorf("HostConfig.Runtime: must be %q", p.Runtime)
	}
	var ro bool
	if json.Unmarshal(h["ReadonlyRootfs"], &ro) != nil || !ro {
		return errors.New("HostConfig.ReadonlyRootfs: must be true")
	}
	var pids int64
	if json.Unmarshal(h["PidsLimit"], &pids) != nil || pids <= 0 {
		return errors.New("HostConfig.PidsLimit: required")
	}
	var mem int64
	if json.Unmarshal(h["Memory"], &mem) != nil || mem <= 0 {
		return errors.New("HostConfig.Memory: required")
	}
	for k, v := range h {
		var err error
		switch k {
		case "NetworkMode", "Runtime", "ReadonlyRootfs", "PidsLimit":
		case "CapDrop":
			var caps []string
			if json.Unmarshal(v, &caps) != nil || !slices.Contains(caps, "ALL") {
				err = errors.New("must drop ALL")
			}
		case "SecurityOpt":
			var opts []string
			if json.Unmarshal(v, &opts) != nil || len(opts) == 0 {
				err = errors.New("must set no-new-privileges")
			}
			for _, o := range opts {
				if o != "no-new-privileges:true" && o != "no-new-privileges" {
					err = fmt.Errorf("%q not allowed", o)
				}
			}
		case "IpcMode":
			if s := str(k); s != "" && s != "none" && s != "private" {
				err = errors.New("must be none or private")
			}
		case "CgroupnsMode":
			if s := str(k); s != "" && s != "private" {
				err = errors.New("must be private")
			}
		case "RestartPolicy":
			var rp struct{ Name string }
			if json.Unmarshal(v, &rp) != nil || (rp.Name != "" && rp.Name != "no") {
				err = errors.New("must be no")
			}
		case "LogConfig":
			var lc struct {
				Type   string
				Config map[string]string
			}
			if json.Unmarshal(v, &lc) != nil || lc.Type != "none" || len(lc.Config) > 0 {
				err = errors.New("must be none")
			}
		case "Tmpfs":
			var t map[string]string
			if json.Unmarshal(v, &t) != nil {
				err = errors.New("bad value")
			}
			for dst := range t {
				if dst != "/tmp" {
					err = fmt.Errorf("%q not allowed", dst)
				}
			}
		case "MaskedPaths", "ReadonlyPaths":
			// An empty list unmasks /proc and /sys: only the default (null).
			if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				err = errors.New("not allowed")
			}
		default:
			if !slices.Contains(freeHost, k) && !isEmpty(v) {
				err = errors.New("not allowed")
			}
		}
		if err != nil {
			return fmt.Errorf("HostConfig.%s: %w", k, err)
		}
	}
	if _, ok := h["CapDrop"]; !ok {
		return errors.New("HostConfig.CapDrop: must drop ALL")
	}
	if _, ok := h["SecurityOpt"]; !ok {
		return errors.New("HostConfig.SecurityOpt: must set no-new-privileges")
	}
	return nil
}

func checkNetworking(v json.RawMessage) error {
	if isEmpty(v) {
		return nil
	}
	var n map[string]json.RawMessage
	if err := strictDecode(v, &n); err != nil {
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

// strictDecode refuses a key given twice: Go keeps the last one, a checker
// reading the first would be fooled.
func strictDecode(b []byte, into *map[string]json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil || t != json.Delim('{') {
		return errors.New("not an object")
	}
	seen := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		k, _ := t.(string)
		lk := lower(k)
		if seen[lk] {
			return fmt.Errorf("duplicate key %q", k)
		}
		seen[lk] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if *into == nil {
			*into = map[string]json.RawMessage{}
		}
		(*into)[k] = raw
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// isEmpty: null, false, 0, "", [] or {}.
func isEmpty(v json.RawMessage) bool {
	switch string(bytes.TrimSpace(v)) {
	case "null", "false", "0", `""`, "[]", "{}":
		return true
	}
	return false
}
