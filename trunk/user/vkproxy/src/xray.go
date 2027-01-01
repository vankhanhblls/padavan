package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func buildOutboundConfig(node ProxyNode, tag string) map[string]interface{} {
	out := map[string]interface{}{
		"tag": tag,
	}

	switch node.Protocol {
	case "vmess":
		out["protocol"] = "vmess"
		sec := node.Security
		if sec == "" {
			sec = "auto"
		}
		out["settings"] = map[string]interface{}{
			"vnext": []interface{}{
				map[string]interface{}{
					"address": node.Host,
					"port":    node.Port,
					"users": []interface{}{
						map[string]interface{}{
							"id":       node.UUID,
							"alterId":  node.AlterID,
							"security": sec,
						},
					},
				},
			},
		}
		out["streamSettings"] = buildStreamSettings(node)

	case "vless":
		out["protocol"] = "vless"
		enc := node.Security
		if enc == "" {
			enc = "none"
		}
		user := map[string]interface{}{
			"id":         node.UUID,
			"encryption": enc,
		}
		if node.Flow != "" {
			user["flow"] = node.Flow
		}
		out["settings"] = map[string]interface{}{
			"vnext": []interface{}{
				map[string]interface{}{
					"address": node.Host,
					"port":    node.Port,
					"users":   []interface{}{user},
				},
			},
		}
		out["streamSettings"] = buildStreamSettings(node)

	case "trojan":
		out["protocol"] = "trojan"
		out["settings"] = map[string]interface{}{
			"servers": []interface{}{
				map[string]interface{}{
					"address":  node.Host,
					"port":     node.Port,
					"password": node.Password,
				},
			},
		}
		out["streamSettings"] = buildStreamSettings(node)

	case "ss":
		out["protocol"] = "shadowsocks"
		out["settings"] = map[string]interface{}{
			"servers": []interface{}{
				map[string]interface{}{
					"address":  node.Host,
					"port":     node.Port,
					"method":   node.Method,
					"password": node.Password,
				},
			},
		}

	case "socks5", "socks4":
		out["protocol"] = "socks"
		srv := map[string]interface{}{
			"address": node.Host,
			"port":    node.Port,
		}
		if node.Username != "" || node.Password != "" {
			srv["users"] = []interface{}{
				map[string]interface{}{
					"user": node.Username,
					"pass": node.Password,
				},
			}
		}
		out["settings"] = map[string]interface{}{
			"servers": []interface{}{srv},
		}

	case "http", "https":
		out["protocol"] = "http"
		srv := map[string]interface{}{
			"address": node.Host,
			"port":    node.Port,
		}
		if node.Username != "" || node.Password != "" {
			srv["users"] = []interface{}{
				map[string]interface{}{
					"user": node.Username,
					"pass": node.Password,
				},
			}
		}
		out["settings"] = map[string]interface{}{
			"servers": []interface{}{srv},
		}
		if node.Protocol == "https" {
			out["streamSettings"] = map[string]interface{}{
				"network":  "tcp",
				"security": "tls",
				"tlsSettings": map[string]interface{}{
					"allowInsecure": true,
					"serverName":    node.Host,
				},
			}
		}

	default:
		out["protocol"] = "blackhole"
	}

	// Enable TCP KeepAlive + TCP_NODELAY on every real proxy outbound so mobile Wi-Fi clients
	// never experience sudden stalls after short idle periods on upstream NAT/VPN links.
	if out["protocol"] != "blackhole" {
		ss, ok := out["streamSettings"].(map[string]interface{})
		if !ok || ss == nil {
			ss = map[string]interface{}{}
			out["streamSettings"] = ss
		}
		sockopt, _ := ss["sockopt"].(map[string]interface{})
		if sockopt == nil {
			sockopt = map[string]interface{}{}
		}
		sockopt["tcpNoDelay"] = true
		sockopt["tcpKeepAliveIdle"] = 30
		sockopt["tcpKeepAliveInterval"] = 10
		ss["sockopt"] = sockopt
	}

	return out
}

func buildStreamSettings(node ProxyNode) map[string]interface{} {
	netType := node.Network
	if netType == "" {
		netType = "tcp"
	}
	ss := map[string]interface{}{
		"network": netType,
	}

	tlsMode := node.TLS
	if tlsMode == "" {
		tlsMode = "none"
	}
	ss["security"] = tlsMode

	if tlsMode == "tls" {
		sni := node.SNI
		if sni == "" {
			sni = node.HostHeader
		}
		if sni == "" {
			sni = node.Host
		}
		tlsCfg := map[string]interface{}{
			"serverName":    sni,
			"allowInsecure": true,
		}
		if node.Fingerprint != "" {
			tlsCfg["fingerprint"] = node.Fingerprint
		}
		if node.ALPN != "" {
			parts := strings.Split(node.ALPN, ",")
			var alpn []string
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					alpn = append(alpn, p)
				}
			}
			if len(alpn) > 0 {
				tlsCfg["alpn"] = alpn
			}
		}
		ss["tlsSettings"] = tlsCfg
	} else if tlsMode == "reality" {
		sni := node.SNI
		if sni == "" {
			sni = node.Host
		}
		fp := node.Fingerprint
		if fp == "" {
			fp = "chrome"
		}
		ss["realitySettings"] = map[string]interface{}{
			"serverName":  sni,
			"fingerprint": fp,
			"publicKey":   node.PublicKey,
			"shortId":     node.ShortID,
			"spiderX":     "/",
		}
	}

	switch netType {
	case "ws":
		path := node.Path
		if path == "" {
			path = "/"
		}
		ws := map[string]interface{}{
			"path": path,
		}
		if node.HostHeader != "" {
			ws["headers"] = map[string]interface{}{
				"Host": node.HostHeader,
			}
		}
		ss["wsSettings"] = ws

	case "grpc":
		svc := node.ServiceName
		if svc == "" {
			svc = node.Path
		}
		ss["grpcSettings"] = map[string]interface{}{
			"serviceName": svc,
		}

	case "httpupgrade":
		path := node.Path
		if path == "" {
			path = "/"
		}
		hu := map[string]interface{}{
			"path": path,
		}
		if node.HostHeader != "" {
			hu["host"] = node.HostHeader
		}
		ss["httpupgradeSettings"] = hu

	case "h2", "http":
		path := node.Path
		if path == "" {
			path = "/"
		}
		h2 := map[string]interface{}{
			"path": path,
		}
		if node.HostHeader != "" {
			h2["host"] = []string{node.HostHeader}
		}
		ss["httpSettings"] = h2
	}

	return ss
}

func buildDeviceInbounds(slot int) []map[string]interface{} {
	return []map[string]interface{}{
		{
			"tag":      fmt.Sprintf("in_dev_%d", slot),
			"listen":   "0.0.0.0",
			"port":     BaseRedirPort + slot,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"network":        "tcp",
				"followRedirect": true,
			},
			"streamSettings": map[string]interface{}{
				"sockopt": map[string]interface{}{
					"tcpNoDelay":           true,
					"tcpKeepAliveIdle":     30,
					"tcpKeepAliveInterval": 10,
				},
			},
		},
		{
			"tag":      fmt.Sprintf("socks_dev_%d", slot),
			"listen":   "127.0.0.1",
			"port":     BaseSocksPort + slot,
			"protocol": "socks",
			"settings": map[string]interface{}{
				"auth": "noauth",
				"udp":  false,
			},
		},
		{
			"tag":      fmt.Sprintf("udp_dev_%d", slot),
			"listen":   "0.0.0.0",
			"port":     BaseUDPTProxyPort + slot,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"network":        "udp",
				"followRedirect": true,
			},
			"streamSettings": map[string]interface{}{
				"sockopt": map[string]interface{}{
					"tproxy": "tproxy",
				},
			},
		},
	}
}

func buildDefaultInbounds() []map[string]interface{} {
	return []map[string]interface{}{
		{
			"tag":      "in_default",
			"listen":   "0.0.0.0",
			"port":     DefaultRedir,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"network":        "tcp",
				"followRedirect": true,
			},
			"streamSettings": map[string]interface{}{
				"sockopt": map[string]interface{}{
					"tcpNoDelay":           true,
					"tcpKeepAliveIdle":     30,
					"tcpKeepAliveInterval": 10,
				},
			},
		},
		{
			"tag":      "socks_default",
			"listen":   "127.0.0.1",
			"port":     DefaultSocks,
			"protocol": "socks",
			"settings": map[string]interface{}{
				"auth": "noauth",
				"udp":  false,
			},
		},
		{
			"tag":      "udp_default",
			"listen":   "0.0.0.0",
			"port":     DefaultUDPTProxy,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"network":        "udp",
				"followRedirect": true,
			},
			"streamSettings": map[string]interface{}{
				"sockopt": map[string]interface{}{
					"tproxy": "tproxy",
				},
			},
		},
	}
}

func (s *AppState) findNodeLocked(id string) (ProxyNode, bool) {
	for _, n := range s.cfg.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return ProxyNode{}, false
}

func (s *AppState) isNodeUsedLocked(nodeID string) bool {
	if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID == nodeID {
		return true
	}
	for _, d := range s.cfg.Devices {
		if d.Mode == "proxy" && d.NodeID == nodeID {
			return true
		}
	}
	return false
}

// buildFullXrayConfigLocked builds the initial Xray JSON config.
// IMPORTANT: outbounds[0] is ALWAYS "block" (blackhole) so NO packet can EVER leak to WAN!
func (s *AppState) buildFullXrayConfigLocked() map[string]interface{} {
	inbounds := []map[string]interface{}{
		{
			"tag":      "api-in",
			"listen":   "127.0.0.1",
			"port":     10085,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"address": "127.0.0.1",
			},
		},
	}
	// CRITICAL: outbounds[0] is ALWAYS blackhole (fail-closed, zero WAN IP leak!)
	outbounds := []map[string]interface{}{
		{
			"tag":      "block",
			"protocol": "blackhole",
			"settings": map[string]interface{}{},
		},
		{
			"tag":      "direct",
			"protocol": "freedom",
			"settings": map[string]interface{}{},
		},
	}
	rules := []map[string]interface{}{
		{
			"type":        "field",
			"ruleTag":     "api-rule",
			"inboundTag":  []string{"api-in"},
			"outboundTag": "api",
		},
	}

	s.activeOut = map[string]bool{"block": true, "direct": true}
	s.activeIn = map[string]bool{"api-in": true}
	s.activeRules = map[string]bool{"api-rule": true}

	// Default policy inbounds
	for _, ib := range buildDefaultInbounds() {
		inbounds = append(inbounds, ib)
		s.activeIn[ib["tag"].(string)] = true
	}
	if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID != "" {
		if node, ok := s.findNodeLocked(s.cfg.DefaultNodeID); ok {
			outTag := "node_" + node.ID
			if !s.activeOut[outTag] {
				outbounds = append(outbounds, buildOutboundConfig(node, outTag))
				s.activeOut[outTag] = true
			}
			rules = append(rules, map[string]interface{}{
				"type":        "field",
				"ruleTag":     "rule_default",
				"inboundTag":  []string{"in_default", "socks_default", "udp_default"},
				"outboundTag": outTag,
			})
			s.activeRules["rule_default"] = true
		}
	}

	// Per-device inbounds, outbounds & rules
	for _, dev := range s.cfg.Devices {
		if dev.Slot <= 0 {
			continue
		}
		if dev.Mode == "proxy" {
			for _, ib := range buildDeviceInbounds(dev.Slot) {
				inbounds = append(inbounds, ib)
				s.activeIn[ib["tag"].(string)] = true
			}
			if node, ok := s.findNodeLocked(dev.NodeID); ok {
				outTag := "node_" + node.ID
				if !s.activeOut[outTag] {
					outbounds = append(outbounds, buildOutboundConfig(node, outTag))
					s.activeOut[outTag] = true
				}
				rTag := fmt.Sprintf("rule_dev_%d", dev.Slot)
				rules = append(rules, map[string]interface{}{
					"type":        "field",
					"ruleTag":     rTag,
					"inboundTag":  []string{fmt.Sprintf("in_dev_%d", dev.Slot), fmt.Sprintf("socks_dev_%d", dev.Slot), fmt.Sprintf("udp_dev_%d", dev.Slot)},
					"outboundTag": outTag,
				})
				s.activeRules[rTag] = true
			}
		}
	}

	return map[string]interface{}{
		"log": map[string]interface{}{
			"loglevel": "warning",
			"error":    XrayLogFile,
		},
		"policy": map[string]interface{}{
			"levels": map[string]interface{}{
				"0": map[string]interface{}{
					"handshake":    8,
					"connIdle":     180,
					"uplinkOnly":   3,
					"downlinkOnly": 5,
					"bufferSize":   32,
				},
			},
			"system": map[string]interface{}{
				"statsInboundUplink":   false,
				"statsInboundDownlink": false,
			},
		},
		"api": map[string]interface{}{
			"tag":      "api",
			"services": []string{"HandlerService", "RoutingService", "StatsService"},
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]interface{}{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}
}

func xrayAPIReady() bool {
	c, err := net.DialTimeout("tcp", XrayAPIServer, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// computeXrayLimits picks safe GOMEMLIMIT & GOMAXPROCS based on router RAM/CPUs so Xray
// never starves kernel Wi-Fi DMA sk_buff allocations or MT7621 Wi-Fi PCIe IRQ cores (CPU2/CPU3).
func computeXrayLimits() (memLimitMB int, maxProcs int) {
	memLimitMB = 48
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.Atoi(fields[1]); err == nil && kb > 0 {
						// Cap Xray heap to ~30% of total RAM (clamped 32..80 MiB)
						mb := (kb / 1024) * 30 / 100
						if mb < 32 {
							mb = 32
						}
						if mb > 80 {
							mb = 80
						}
						memLimitMB = mb
					}
				}
				break
			}
		}
	}
	ncpu := runtime.NumCPU()
	if ncpu >= 4 {
		// MT7621A: keep CPU2 (5GHz rai0) and CPU3 (2.4GHz ra0) free for Wi-Fi PCIe IRQs/tasklets!
		maxProcs = 2
	} else {
		maxProcs = 1
	}
	return memLimitMB, maxProcs
}

// isolateXrayFromWiFiCores lowers Xray scheduling priority (+5 nice) and, on 4-core MIPS (MT7621A),
// pins Xray to CPU0+CPU1 (mask 0x3) so Wi-Fi PCIe IRQs/softirqs on CPU2+CPU3 never stall under VPN load.
func isolateXrayFromWiFiCores(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 5)
	if (runtime.GOARCH == "mipsle" || runtime.GOARCH == "mips") && runtime.NumCPU() >= 4 {
		const sysSchedSetaffinityMIPSO32 = 4239
		var mask uint32 = 0x3 // CPU0 | CPU1 (leaves CPU2=5GHz Wi-Fi, CPU3=2.4GHz Wi-Fi untouched)
		_, _, _ = syscall.Syscall(sysSchedSetaffinityMIPSO32, uintptr(pid), unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask)))
	}
}

func (s *AppState) startXrayLocked() error {
	_ = os.MkdirAll(RunDir, 0755)
	cfgObj := s.buildFullXrayConfigLocked()
	data, err := json.MarshalIndent(cfgObj, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(XrayConfig, data, 0644); err != nil {
		return err
	}

	// Raise FD limit for high-concurrency multi-device proxying (default on Padavan is only 1024!)
	_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: 16384, Max: 16384})

	// Kill any old Xray instance
	_ = exec.Command("killall", "xray").Run()
	time.Sleep(200 * time.Millisecond)

	memMB, maxProcs := computeXrayLimits()
	cmd := exec.Command(XrayBin, "run", "-c", XrayConfig)
	cmd.Env = append(os.Environ(),
		"GOGC=50",
		fmt.Sprintf("GOMEMLIMIT=%dMiB", memMB),
		fmt.Sprintf("GOMAXPROCS=%d", maxProcs),
	)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		logApp("Lỗi khởi chạy Xray: %v", err)
		return err
	}
	if cmd.Process != nil {
		isolateXrayFromWiFiCores(cmd.Process.Pid)
	}
	go func() {
		_ = cmd.Wait()
	}()

	for i := 0; i < 30; i++ {
		if xrayAPIReady() {
			s.xrayRunning = true
			if s.dnsMgr != nil {
				s.dnsMgr.SyncFromConfig(s.cfg)
				s.dnsMgr.ResetAll()
			}
			logApp("Xray-core đã khởi động thành công (API %s)", XrayAPIServer)
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.xrayRunning = false
	return fmt.Errorf("Xray không phản hồi trên cổng API %s", XrayAPIServer)
}

func (s *AppState) ensureXrayRunningLocked() error {
	if s.xrayRunning && xrayAPIReady() {
		return nil
	}
	return s.startXrayLocked()
}

func runXrayAPI(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	fullArgs := append([]string{"api"}, args...)
	cmd := exec.CommandContext(ctx, XrayBin, fullArgs...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func writeTempJSON(prefix string, obj interface{}) (string, error) {
	_ = os.MkdirAll(RunDir, 0755)
	name := filepath.Join(RunDir, fmt.Sprintf("%s_%d_%d.json", prefix, time.Now().UnixNano(), rand.Intn(9999)))
	b, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(name, b, 0644); err != nil {
		return "", err
	}
	return name, nil
}

func (s *AppState) apiEnsureOutboundLocked(node ProxyNode) error {
	tag := "node_" + node.ID
	if s.activeOut[tag] {
		return nil
	}
	f, err := writeTempJSON("ado", map[string]interface{}{
		"outbounds": []interface{}{buildOutboundConfig(node, tag)},
	})
	if err != nil {
		return err
	}
	defer os.Remove(f)
	out, err := runXrayAPI("ado", "--server="+XrayAPIServer, f)
	if err != nil && !strings.Contains(out, "already exists") {
		return fmt.Errorf("xray api ado: %v (%s)", err, strings.TrimSpace(out))
	}
	s.activeOut[tag] = true
	return nil
}

func (s *AppState) apiRemoveOutboundLocked(tag string) {
	if tag == "block" || tag == "direct" {
		return
	}
	if s.activeOut[tag] {
		_, _ = runXrayAPI("rmo", "--server="+XrayAPIServer, tag)
		delete(s.activeOut, tag)
	}
}

// HotReloadNodeLocked replaces an edited ProxyNode's outbound in Xray without disturbing
// devices bound to other nodes, then bounces only the slots using this edited node.
func (s *AppState) HotReloadNodeLocked(node ProxyNode) error {
	if !s.cfg.Enabled || !s.isNodeUsedLocked(node.ID) {
		return nil
	}
	if !s.xrayRunning || !xrayAPIReady() {
		return s.startXrayLocked()
	}
	tag := "node_" + node.ID
	if s.activeOut[tag] {
		_, _ = runXrayAPI("rmo", "--server="+XrayAPIServer, tag)
		delete(s.activeOut, tag)
	}
	if err := s.apiEnsureOutboundLocked(node); err != nil {
		return err
	}
	if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID == node.ID {
		s.apiBounceDefaultInboundLocked()
	}
	for _, dev := range s.cfg.Devices {
		if dev.Mode == "proxy" && dev.NodeID == node.ID && dev.Slot > 0 {
			s.apiBounceDeviceInboundLocked(dev.Slot)
		}
	}
	return nil
}

func (s *AppState) apiEnsureDeviceInboundsLocked(slot int) error {
	inTag := fmt.Sprintf("in_dev_%d", slot)
	socksTag := fmt.Sprintf("socks_dev_%d", slot)
	udpTag := fmt.Sprintf("udp_dev_%d", slot)
	if s.activeIn[inTag] && s.activeIn[socksTag] && s.activeIn[udpTag] {
		return nil
	}
	var toAdd []interface{}
	for _, ib := range buildDeviceInbounds(slot) {
		t := ib["tag"].(string)
		if !s.activeIn[t] {
			toAdd = append(toAdd, ib)
		}
	}
	if len(toAdd) == 0 {
		return nil
	}
	f, err := writeTempJSON("adi", map[string]interface{}{"inbounds": toAdd})
	if err != nil {
		return err
	}
	defer os.Remove(f)
	out, err := runXrayAPI("adi", "--server="+XrayAPIServer, f)
	if err != nil && !strings.Contains(out, "already exists") {
		return fmt.Errorf("xray api adi: %v (%s)", err, strings.TrimSpace(out))
	}
	s.activeIn[inTag] = true
	s.activeIn[socksTag] = true
	s.activeIn[udpTag] = true
	return nil
}

// apiBounceDeviceInboundLocked closes stale TCP/UDP connections & flushes DNS cache ONLY for this single device's slot
// while its iptables Kill-Switch remains locked (zero WAN IP leak, zero impact on any other device).
func (s *AppState) apiBounceDeviceInboundLocked(slot int) {
	inTag := fmt.Sprintf("in_dev_%d", slot)
	udpTag := fmt.Sprintf("udp_dev_%d", slot)
	for _, t := range []string{inTag, udpTag} {
		if s.activeIn[t] {
			_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, t)
			delete(s.activeIn, t)
		}
	}
	ibs := buildDeviceInbounds(slot)
	f, err := writeTempJSON("adi_bounce", map[string]interface{}{"inbounds": []interface{}{ibs[0], ibs[2]}})
	if err == nil {
		defer os.Remove(f)
		if _, err := runXrayAPI("adi", "--server="+XrayAPIServer, f); err == nil {
			s.activeIn[inTag] = true
			s.activeIn[udpTag] = true
		}
	}
	if s.dnsMgr != nil {
		s.dnsMgr.ResetSlot(slot)
	}
}

// apiBounceDefaultInboundLocked refreshes connections ONLY for unassigned / Mode="default" devices
// without touching any device configured with its own dedicated proxy!
func (s *AppState) apiBounceDefaultInboundLocked() {
	for _, t := range []string{"in_default", "udp_default"} {
		if s.activeIn[t] {
			_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, t)
			delete(s.activeIn, t)
		}
	}
	ibs := buildDefaultInbounds()
	f, err := writeTempJSON("adi_def_bounce", map[string]interface{}{"inbounds": []interface{}{ibs[0], ibs[2]}})
	if err == nil {
		defer os.Remove(f)
		if _, err := runXrayAPI("adi", "--server="+XrayAPIServer, f); err == nil {
			s.activeIn["in_default"] = true
			s.activeIn["udp_default"] = true
		}
	}
	if s.dnsMgr != nil {
		s.dnsMgr.ResetSlot(0)
	}
}

func (s *AppState) apiRemoveDeviceInboundsLocked(slot int) {
	for _, t := range []string{fmt.Sprintf("in_dev_%d", slot), fmt.Sprintf("socks_dev_%d", slot), fmt.Sprintf("udp_dev_%d", slot)} {
		if s.activeIn[t] {
			_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, t)
			delete(s.activeIn, t)
		}
	}
	if s.dnsMgr != nil {
		s.dnsMgr.StopSlot(slot)
	}
}

func (s *AppState) apiSetRuleLocked(ruleTag string, inboundTags []string, outboundTag string) error {
	// 1. Remove previous rule for THIS slot only (other devices' rules are untouched!).
	// During the ~15ms gap, Xray default outbound[0] is "block" (blackhole) -> ZERO IP leak!
	if s.activeRules[ruleTag] {
		_, _ = runXrayAPI("rmrules", "--server="+XrayAPIServer, ruleTag)
		delete(s.activeRules, ruleTag)
	}
	if outboundTag == "" || outboundTag == "block" {
		return nil
	}
	f, err := writeTempJSON("adr", map[string]interface{}{
		"routing": map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"type":        "field",
					"ruleTag":     ruleTag,
					"inboundTag":  inboundTags,
					"outboundTag": outboundTag,
				},
			},
		},
	})
	if err != nil {
		return err
	}
	defer os.Remove(f)
	out, err := runXrayAPI("adrules", "--server="+XrayAPIServer, "-append", f)
	if err != nil {
		return fmt.Errorf("xray api adrules: %v (%s)", err, strings.TrimSpace(out))
	}
	s.activeRules[ruleTag] = true
	return nil
}

// HotSwitchDeviceLocked updates ONE device's proxy/firewall with ZERO impact on other devices and ZERO IP leak.
func (s *AppState) HotSwitchDeviceLocked(dev DeviceRule, oldDev *DeviceRule) error {
	if !s.cfg.Enabled {
		return s.applyFirewallLocked()
	}
	if err := s.ensureXrayRunningLocked(); err != nil {
		return err
	}

	fwChanged := true
	if oldDev != nil &&
		oldDev.Mode == dev.Mode &&
		oldDev.Slot == dev.Slot &&
		oldDev.KillSwitch == dev.KillSwitch &&
		oldDev.BlockWebRTC == dev.BlockWebRTC &&
		oldDev.Isolate == dev.Isolate &&
		oldDev.BlockAdminUI == dev.BlockAdminUI {
		// Pure proxy-to-proxy switch on the SAME device: iptables Kill-Switch & Redirect stay 100% locked untouched!
		fwChanged = false
	}

	ruleTag := fmt.Sprintf("rule_dev_%d", dev.Slot)
	inTags := []string{fmt.Sprintf("in_dev_%d", dev.Slot), fmt.Sprintf("socks_dev_%d", dev.Slot), fmt.Sprintf("udp_dev_%d", dev.Slot)}

	switch dev.Mode {
	case "proxy":
		node, ok := s.findNodeLocked(dev.NodeID)
		if !ok {
			return fmt.Errorf("không tìm thấy máy chủ proxy %s", dev.NodeID)
		}
		// 1. Add target outbound first (other devices untouched)
		if err := s.apiEnsureOutboundLocked(node); err != nil {
			return err
		}
		// 2. Ensure dedicated per-device TCP + loopback SOCKS5 inbounds exist in Xray
		if err := s.apiEnsureDeviceInboundsLocked(dev.Slot); err != nil {
			return err
		}
		// 3. Ensure dedicated zero-leak DNS proxy listener is up for this device slot
		if s.dnsMgr != nil {
			if err := s.dnsMgr.EnsureSlot(dev.Slot); err != nil {
				return err
			}
		}
		// 4. Apply atomic firewall BEFORE or while Kill-Switch is locked
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		// 5. Atomically swap ONLY this device's TCP + DNS-SOCKS5 routing rule (gap hits blackhole -> 0% WAN leak!)
		if err := s.apiSetRuleLocked(ruleTag, inTags, "node_"+node.ID); err != nil {
			return err
		}
		// 6. Bounce ONLY this device's TCP inbound & flush its DNS cache so existing connections switch immediately
		if oldDev != nil && oldDev.Mode == "proxy" && oldDev.NodeID != dev.NodeID {
			s.apiBounceDeviceInboundLocked(dev.Slot)
		}
		logApp("Chuyển proxy thiết bị %s (slot %d) -> [%s] không gián đoạn thiết bị khác", dev.MAC, dev.Slot, node.Name)

	case "block":
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		_ = s.apiSetRuleLocked(ruleTag, inTags, "block")
		s.apiRemoveDeviceInboundsLocked(dev.Slot)
		logApp("Ngắt mạng thiết bị %s", dev.MAC)

	case "default":
		if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID != "" && s.dnsMgr != nil {
			_ = s.dnsMgr.EnsureSlot(0)
		}
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		_ = s.apiSetRuleLocked(ruleTag, inTags, "")
		s.apiRemoveDeviceInboundsLocked(dev.Slot)
		logApp("Đặt thiết bị %s theo mạng mặc định (thiết bị mới)", dev.MAC)

	default: // direct
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		_ = s.apiSetRuleLocked(ruleTag, inTags, "")
		s.apiRemoveDeviceInboundsLocked(dev.Slot)
		logApp("Đặt thiết bị %s về mạng gốc (Trực tiếp)", dev.MAC)
	}

	// 6. Garbage-collect old node outbound ONLY if no other device uses it
	if oldDev != nil && oldDev.NodeID != "" && oldDev.NodeID != dev.NodeID {
		if !s.isNodeUsedLocked(oldDev.NodeID) {
			s.apiRemoveOutboundLocked("node_" + oldDev.NodeID)
		}
	}
	return nil
}

// CheckNode tests a single ProxyNode through a temporary isolated Xray loopback SOCKS5 inbound/outbound.
// Does NOT touch or disturb any active device routing or inbounds!
func (s *AppState) CheckNode(node ProxyNode) ProxyNode {
	s.mu.Lock()
	err := s.ensureXrayRunningLocked()
	s.mu.Unlock()
	if err != nil {
		node.Status = "fail"
		node.CheckErr = "Xray chưa chạy: " + err.Error()
		node.CheckedAt = time.Now().Format("15:04:05")
		return node
	}

	// Allocate random loopback port in 25000..35000
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		node.Status = "fail"
		node.CheckErr = "Không tạo được cổng kiểm tra"
		node.CheckedAt = time.Now().Format("15:04:05")
		return node
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	suffix := fmt.Sprintf("%d_%d", time.Now().UnixNano()%1000000, rand.Intn(9999))
	inTag := "chk_in_" + suffix
	outTag := "chk_out_" + suffix
	ruleTag := "chk_rule_" + suffix

	inFile, err := writeTempJSON("chki", map[string]interface{}{
		"inbounds": []interface{}{
			map[string]interface{}{
				"tag":      inTag,
				"listen":   "127.0.0.1",
				"port":     port,
				"protocol": "socks",
				"settings": map[string]interface{}{"auth": "noauth", "udp": false},
			},
		},
	})
	if err != nil {
		node.Status = "fail"
		node.CheckErr = err.Error()
		return node
	}
	defer os.Remove(inFile)

	outFile, err := writeTempJSON("chko", map[string]interface{}{
		"outbounds": []interface{}{buildOutboundConfig(node, outTag)},
	})
	if err != nil {
		node.Status = "fail"
		node.CheckErr = err.Error()
		return node
	}
	defer os.Remove(outFile)

	ruleFile, err := writeTempJSON("chkr", map[string]interface{}{
		"routing": map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"type":        "field",
					"ruleTag":     ruleTag,
					"inboundTag":  []string{inTag},
					"outboundTag": outTag,
				},
			},
		},
	})
	if err != nil {
		node.Status = "fail"
		node.CheckErr = err.Error()
		return node
	}
	defer os.Remove(ruleFile)

	// Serialize only the tiny xray api calls (never hold lock during HTTP check!)
	s.mu.Lock()
	_, e1 := runXrayAPI("ado", "--server="+XrayAPIServer, outFile)
	_, e2 := runXrayAPI("adi", "--server="+XrayAPIServer, inFile)
	_, e3 := runXrayAPI("adrules", "--server="+XrayAPIServer, "-append", ruleFile)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		_, _ = runXrayAPI("rmrules", "--server="+XrayAPIServer, ruleTag)
		_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, inTag)
		_, _ = runXrayAPI("rmo", "--server="+XrayAPIServer, outTag)
		s.mu.Unlock()
	}()

	if e1 != nil || e2 != nil || e3 != nil {
		node.Status = "fail"
		node.CheckErr = "Cấu hình node không hợp lệ với Xray"
		node.CheckedAt = time.Now().Format("15:04:05")
		return node
	}

	socksAddr := fmt.Sprintf("127.0.0.1:%d", port)
	client := &http.Client{
		Timeout: 9 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialSocks5(ctx, socksAddr, addr)
			},
			DisableKeepAlives: true,
		},
	}

	start := time.Now()
	resp, err := client.Get("http://ip-api.com/json/?fields=status,country,countryCode,isp,query")
	if err != nil {
		// Fallback endpoint
		start = time.Now()
		resp, err = client.Get("http://ifconfig.me/ip")
		if err != nil {
			node.Status = "fail"
			node.LatencyMs = 0
			node.ExitIP = ""
			node.Country = ""
			node.ISP = ""
			node.CheckErr = "Không kết nối được / Timeout"
			node.CheckedAt = time.Now().Format("15:04:05")
			return node
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		node.Status = "ok"
		node.LatencyMs = int(time.Since(start).Milliseconds())
		node.ExitIP = strings.TrimSpace(string(body))
		node.Country = "OK"
		node.ISP = ""
		node.CheckErr = ""
		node.CheckedAt = time.Now().Format("15:04:05")
		return node
	}
	defer resp.Body.Close()
	latency := int(time.Since(start).Milliseconds())
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	var info struct {
		Status      string `json:"status"`
		Country     string `json:"country"`
		CountryCode string `json:"countryCode"`
		ISP         string `json:"isp"`
		Query       string `json:"query"`
	}
	if err := json.Unmarshal(body, &info); err == nil && info.Query != "" {
		node.Status = "ok"
		node.LatencyMs = latency
		node.ExitIP = info.Query
		if info.CountryCode != "" {
			node.Country = fmt.Sprintf("%s (%s)", info.Country, info.CountryCode)
		} else {
			node.Country = info.Country
		}
		node.ISP = info.ISP
		node.CheckErr = ""
	} else {
		node.Status = "fail"
		node.CheckErr = "Phản hồi kiểm tra không hợp lệ"
	}
	node.CheckedAt = time.Now().Format("15:04:05")
	return node
}

// Pure-Go minimal SOCKS5 client (RFC 1928, no external dependency!)
func dialSocks5(ctx context.Context, proxyAddr, targetAddr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	dl := time.Now().Add(6 * time.Second)
	if ctxDl, ok := ctx.Deadline(); ok && ctxDl.Before(dl) {
		dl = ctxDl
	}
	_ = conn.SetDeadline(dl)

	// Greeting: VER=5, NMETHODS=1, METHOD=0 (no auth)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	rep := make([]byte, 2)
	if _, err := io.ReadFull(conn, rep); err != nil || rep[0] != 0x05 || rep[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 greeting failed")
	}

	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	var req bytes.Buffer
	req.Write([]byte{0x05, 0x01, 0x00}) // VER, CMD=CONNECT, RSV
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req.WriteByte(0x01)
			req.Write(ip4)
		} else {
			req.WriteByte(0x04)
			req.Write(ip.To16())
		}
	} else {
		req.WriteByte(0x03) // DOMAINNAME
		req.WriteByte(byte(len(host)))
		req.WriteString(host)
	}
	pbuf := make([]byte, 2)
	binary.BigEndian.PutUint16(pbuf, uint16(portNum))
	req.Write(pbuf)

	if _, err := conn.Write(req.Bytes()); err != nil {
		_ = conn.Close()
		return nil, err
	}

	hdr := make([]byte, 4)
	if _, err := io.ReadFull(conn, hdr); err != nil || hdr[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect rejected (code %d)", hdr[1])
	}
	// Consume bound address
	switch hdr[3] {
	case 0x01:
		_, _ = io.ReadFull(conn, make([]byte, 4+2))
	case 0x03:
		lb := make([]byte, 1)
		_, _ = io.ReadFull(conn, lb)
		_, _ = io.ReadFull(conn, make([]byte, int(lb[0])+2))
	case 0x04:
		_, _ = io.ReadFull(conn, make([]byte, 16+2))
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func readTailFile(path string, maxLines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > maxLines*2 {
			lines = lines[len(lines)-maxLines:]
		}
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}
