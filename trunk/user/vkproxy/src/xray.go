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
	"strconv"
	"strings"
	"syscall"
	"time"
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

func buildDNSOutboundConfig(nodeID string) map[string]interface{} {
	return map[string]interface{}{
		"tag":      "dns_out_" + nodeID,
		"protocol": "dns",
		"settings": map[string]interface{}{
			"network": "tcp",
			"address": "8.8.8.8",
			"port":    53,
		},
		"proxySettings": map[string]interface{}{
			"tag": "node_" + nodeID,
		},
	}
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
			"sniffing": map[string]interface{}{
				"enabled":      true,
				"destOverride": []string{"http", "tls"},
			},
		},
		{
			"tag":      fmt.Sprintf("dns_dev_%d", slot),
			"listen":   "0.0.0.0",
			"port":     BaseDNSPort + slot,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"address": "8.8.8.8",
				"port":    53,
				"network": "tcp,udp",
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
			"sniffing": map[string]interface{}{
				"enabled":      true,
				"destOverride": []string{"http", "tls"},
			},
		},
		{
			"tag":      "dns_default",
			"listen":   "0.0.0.0",
			"port":     DefaultDNS,
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{
				"address": "8.8.8.8",
				"port":    53,
				"network": "tcp,udp",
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
			dnsOutTag := "dns_out_" + node.ID
			if !s.activeOut[outTag] {
				outbounds = append(outbounds, buildOutboundConfig(node, outTag))
				s.activeOut[outTag] = true
			}
			if !s.activeOut[dnsOutTag] {
				outbounds = append(outbounds, buildDNSOutboundConfig(node.ID))
				s.activeOut[dnsOutTag] = true
			}
			rules = append(rules, map[string]interface{}{
				"type":        "field",
				"ruleTag":     "rule_default",
				"inboundTag":  []string{"in_default"},
				"outboundTag": outTag,
			})
			rules = append(rules, map[string]interface{}{
				"type":        "field",
				"ruleTag":     "rule_dns_default",
				"inboundTag":  []string{"dns_default"},
				"outboundTag": dnsOutTag,
			})
			s.activeRules["rule_default"] = true
			s.activeRules["rule_dns_default"] = true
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
				dnsOutTag := "dns_out_" + node.ID
				if !s.activeOut[outTag] {
					outbounds = append(outbounds, buildOutboundConfig(node, outTag))
					s.activeOut[outTag] = true
				}
				if !s.activeOut[dnsOutTag] {
					outbounds = append(outbounds, buildDNSOutboundConfig(node.ID))
					s.activeOut[dnsOutTag] = true
				}
				rTag := fmt.Sprintf("rule_dev_%d", dev.Slot)
				rDnsTag := fmt.Sprintf("rule_dns_%d", dev.Slot)
				rules = append(rules, map[string]interface{}{
					"type":        "field",
					"ruleTag":     rTag,
					"inboundTag":  []string{fmt.Sprintf("in_dev_%d", dev.Slot)},
					"outboundTag": outTag,
				})
				rules = append(rules, map[string]interface{}{
					"type":        "field",
					"ruleTag":     rDnsTag,
					"inboundTag":  []string{fmt.Sprintf("dns_dev_%d", dev.Slot)},
					"outboundTag": dnsOutTag,
				})
				s.activeRules[rTag] = true
				s.activeRules[rDnsTag] = true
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
					"handshake":    4,
					"connIdle":     180,
					"uplinkOnly":   2,
					"downlinkOnly": 5,
					"bufferSize":   4,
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

	cmd := exec.Command(XrayBin, "run", "-c", XrayConfig)
	cmd.Env = append(os.Environ(), "GOGC=50", "GOMEMLIMIT=180MiB", "GOMAXPROCS=4")
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		logApp("Lỗi khởi chạy Xray: %v", err)
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()

	for i := 0; i < 30; i++ {
		if xrayAPIReady() {
			s.xrayRunning = true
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
	dnsTag := "dns_out_" + node.ID
	var toAdd []interface{}
	if !s.activeOut[tag] {
		toAdd = append(toAdd, buildOutboundConfig(node, tag))
	}
	if !s.activeOut[dnsTag] {
		toAdd = append(toAdd, buildDNSOutboundConfig(node.ID))
	}
	if len(toAdd) == 0 {
		return nil
	}
	f, err := writeTempJSON("ado", map[string]interface{}{
		"outbounds": toAdd,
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
	s.activeOut[dnsTag] = true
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
	if strings.HasPrefix(tag, "node_") {
		dnsTag := "dns_out_" + strings.TrimPrefix(tag, "node_")
		if s.activeOut[dnsTag] {
			_, _ = runXrayAPI("rmo", "--server="+XrayAPIServer, dnsTag)
			delete(s.activeOut, dnsTag)
		}
	}
}

func (s *AppState) apiEnsureDeviceInboundsLocked(slot int) error {
	inTag := fmt.Sprintf("in_dev_%d", slot)
	dnsTag := fmt.Sprintf("dns_dev_%d", slot)
	if s.activeIn[inTag] && s.activeIn[dnsTag] {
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
	s.activeIn[dnsTag] = true
	return nil
}

// apiBounceDeviceInboundLocked closes stale TCP connections ONLY for this single device's slot
// while its iptables Kill-Switch remains locked (zero WAN IP leak, zero impact on any other device).
func (s *AppState) apiBounceDeviceInboundLocked(slot int) {
	inTag := fmt.Sprintf("in_dev_%d", slot)
	if s.activeIn[inTag] {
		_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, inTag)
		delete(s.activeIn, inTag)
	}
	ib := buildDeviceInbounds(slot)[0]
	f, err := writeTempJSON("adi_bounce", map[string]interface{}{"inbounds": []interface{}{ib}})
	if err != nil {
		return
	}
	defer os.Remove(f)
	if _, err := runXrayAPI("adi", "--server="+XrayAPIServer, f); err == nil {
		s.activeIn[inTag] = true
	}
}

func (s *AppState) apiRemoveDeviceInboundsLocked(slot int) {
	for _, t := range []string{fmt.Sprintf("in_dev_%d", slot), fmt.Sprintf("dns_dev_%d", slot)} {
		if s.activeIn[t] {
			_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, t)
			delete(s.activeIn, t)
		}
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
	ruleDNSTag := fmt.Sprintf("rule_dns_%d", dev.Slot)
	inTCP := []string{fmt.Sprintf("in_dev_%d", dev.Slot)}
	inDNS := []string{fmt.Sprintf("dns_dev_%d", dev.Slot)}

	switch dev.Mode {
	case "proxy":
		node, ok := s.findNodeLocked(dev.NodeID)
		if !ok {
			return fmt.Errorf("không tìm thấy node proxy %s", dev.NodeID)
		}
		// 1. Add target outbound + DNS-over-TCP outbound first (other devices untouched)
		if err := s.apiEnsureOutboundLocked(node); err != nil {
			return err
		}
		// 2. Ensure dedicated per-device inbounds exist
		if err := s.apiEnsureDeviceInboundsLocked(dev.Slot); err != nil {
			return err
		}
		// 3. Apply atomic firewall BEFORE or while Kill-Switch is locked
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		// 4. Atomically swap ONLY this device's TCP + DNS routing rules (gap hits blackhole -> 0% WAN leak!)
		if err := s.apiSetRuleLocked(ruleTag, inTCP, "node_"+node.ID); err != nil {
			return err
		}
		if err := s.apiSetRuleLocked(ruleDNSTag, inDNS, "dns_out_"+node.ID); err != nil {
			return err
		}
		// 5. Bounce ONLY this device's TCP inbound so existing connections immediately take the new proxy IP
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
		_ = s.apiSetRuleLocked(ruleTag, inTCP, "block")
		_ = s.apiSetRuleLocked(ruleDNSTag, inDNS, "block")
		s.apiRemoveDeviceInboundsLocked(dev.Slot)
		logApp("Chặn Internet thiết bị %s", dev.MAC)

	default: // direct
		if fwChanged {
			if err := s.applyFirewallLocked(); err != nil {
				return err
			}
		}
		_ = s.apiSetRuleLocked(ruleTag, inTCP, "")
		_ = s.apiSetRuleLocked(ruleDNSTag, inDNS, "")
		s.apiRemoveDeviceInboundsLocked(dev.Slot)
		logApp("Đặt thiết bị %s về mạng gốc (Direct)", dev.MAC)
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
	d := net.Dialer{Timeout: 6 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))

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
