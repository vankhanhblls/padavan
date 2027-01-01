package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
)

func runCmd(name string, args ...string) error {
	return exec.Command(name, args...).Run()
}

func runCmdOut(name string, args ...string) string {
	b, _ := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(b))
}

func tuneSystemForProxy() {
	sysctls := map[string]string{
		"/proc/sys/net/netfilter/nf_conntrack_max":                     "65536",
		"/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_established": "1800",
		"/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_time_wait":   "20",
		"/proc/sys/net/netfilter/nf_conntrack_udp_timeout":             "30",
		"/proc/sys/net/netfilter/nf_conntrack_udp_timeout_stream":      "90",
		"/proc/sys/net/netfilter/nf_conntrack_tcp_be_liberal":          "1",
		"/proc/sys/net/netfilter/nf_conntrack_tcp_no_window_check":     "1",
		"/proc/sys/net/core/rmem_max":                                  "1048576",
		"/proc/sys/net/core/wmem_max":                                  "1048576",
		"/proc/sys/net/core/netdev_max_backlog":                        "2048",
		"/proc/sys/net/core/somaxconn":                                 "1024",
		"/proc/sys/net/ipv4/tcp_rmem":                                  "4096 87380 1048576",
		"/proc/sys/net/ipv4/tcp_wmem":                                  "4096 65536 1048576",
		"/proc/sys/net/ipv4/tcp_tw_reuse":                              "1",
		"/proc/sys/net/ipv4/tcp_fin_timeout":                           "10",
		"/proc/sys/net/ipv4/tcp_keepalive_time":                        "30",
		"/proc/sys/net/ipv4/tcp_keepalive_intvl":                       "10",
		"/proc/sys/net/ipv4/tcp_keepalive_probes":                      "3",
		"/proc/sys/net/ipv4/tcp_slow_start_after_idle":                 "0",
		"/proc/sys/net/ipv4/tcp_mtu_probing":                           "1",
		"/proc/sys/net/ipv4/tcp_ecn":                                   "0",
		"/proc/sys/net/ipv4/tcp_frto":                                  "2",
		"/proc/sys/net/ipv4/tcp_sack":                                  "1",
		"/proc/sys/net/ipv4/tcp_dsack":                                 "1",
		"/proc/sys/net/ipv4/tcp_fack":                                  "1",
		"/proc/sys/fs/file-max":                                        "65535",
	}
	for p, v := range sysctls {
		_ = os.WriteFile(p, []byte(v+"\n"), 0644)
	}
}

// addFastBlockRule uses REJECT (instant ICMP port-unreachable / TCP RST) when supported so
// Wi-Fi mobile devices immediately fall back from QUIC/DoQ/IPv6 to TCP/IPv4 instead of stalling 2-5s!
func addFastBlockRule(tool string, args []string, rejectWith string) {
	if rejectWith != "" {
		rejArgs := append(append([]string{}, args...), "-j", "REJECT", "--reject-with", rejectWith)
		if runCmd(tool, rejArgs...) == nil {
			return
		}
	}
	dropArgs := append(append([]string{}, args...), "-j", "DROP")
	_ = runCmd(tool, dropArgs...)
}

func getRouterLANInfo() (ip string, subnet string, br0MAC string) {
	ip = runCmdOut("nvram", "get", "lan_ipaddr")
	if ip == "" {
		ip = "192.168.2.1"
	}
	mask := runCmdOut("nvram", "get", "lan_netmask")
	if mask == "" {
		mask = "255.255.255.0"
	}
	parsedIP := net.ParseIP(ip).To4()
	parsedMask := net.IPMask(net.ParseIP(mask).To4())
	if parsedIP != nil && parsedMask != nil {
		ones, _ := parsedMask.Size()
		netIP := parsedIP.Mask(parsedMask)
		subnet = fmt.Sprintf("%s/%d", netIP.String(), ones)
	} else {
		subnet = "192.168.2.0/24"
	}

	if iface, err := net.InterfaceByName("br0"); err == nil && len(iface.HardwareAddr) == 6 {
		br0MAC = strings.ToLower(iface.HardwareAddr.String())
	}
	return ip, subnet, br0MAC
}

func ensureKernelModules() {
	for _, mod := range []string{
		"ipt_REDIRECT", "xt_REDIRECT", "ipt_REJECT", "ip6t_REJECT", "xt_TCPMSS",
		"iptable_mangle", "nf_tproxy_core", "xt_TPROXY", "xt_socket",
		"ebtables", "ebtable_filter", "ebt_ip", "ebt_arp",
	} {
		_ = runCmd("modprobe", mod)
	}
}

func ensureTProxyRouting(active bool) bool {
	_ = runCmd("ip", "rule", "del", "fwmark", "1", "table", "100")
	if !active {
		_ = runCmd("ip", "route", "flush", "table", "100")
		return false
	}
	if err := runCmd("ip", "rule", "add", "fwmark", "1", "table", "100"); err != nil {
		return false
	}
	if err := runCmd("ip", "route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", "100"); err != nil {
		return false
	}
	return true
}

func ensureNoHWNatBypass(active bool) {
	const activeMarker = "/tmp/vkproxy/active"
	if !active {
		_ = os.Remove(activeMarker)
		return
	}
	_ = os.MkdirAll(RunDir, 0755)
	_ = os.WriteFile(activeMarker, []byte("1\n"), 0644)
	// Disable hw_nat (especially PPE wifi_offload!), SFE fast_classifier, and software fastnat
	// when Kill-Switch / per-device proxy is active so Wi-Fi & WAN flows never bypass iptables
	// or suffer MTK PPE Wi-Fi offload packet stalls/drops!
	_ = runCmd("sh", "-c", "lsmod | grep -q '^hw_nat ' && rmmod hw_nat 2>/dev/null || true")
	_ = runCmd("sh", "-c", "lsmod | grep -q '^fast_classifier ' && rmmod fast_classifier 2>/dev/null || true")
	_ = os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_fastnat", []byte("0\n"), 0644)
	_ = os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_tcp_be_liberal", []byte("1\n"), 0644)
	_ = os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_tcp_no_window_check", []byte("1\n"), 0644)
}

// applyFirewallLocked atomically swaps IPv4 iptables, IPv6 ip6tables & L2 ebtables chains (A <-> B)
// so there is ZERO ms gap where Kill-Switch, DNS redirection, WebRTC block, or Isolation is absent!
//
// CRITICAL DNS LEAK FIX:
// 1. Per-device UDP/TCP port 53 REDIRECT runs BEFORE "-d <lanIP> -j RETURN", so DNS queries sent to
//    the router's own LAN IP (192.168.2.1:53 via DHCP) are intercepted and tunneled through Xray's
//    DNS-over-TCP outbound via the device's own proxy (NEVER hitting local dnsmasq -> ISP DNS!).
// 2. IPv6 traffic & IPv6 DNS (port 53) are strictly blocked via ip6tables for proxied devices so
//    dual-stack ISPs/4G SIMs cannot leak real IPv6 or ISP DNSv6!
func (s *AppState) applyFirewallLocked() error {
	ensureKernelModules()
	lanIP, lanSubnet, br0MAC := getRouterLANInfo()

	oldTag := s.activeFWTag
	newTag := "A"
	if oldTag == "A" {
		newTag = "B"
	}

	natNew := "VKPROXY_NAT_" + newTag
	mangleNew := "VKPROXY_MANGLE_" + newTag
	fwdNew := "VKPROXY_FWD_" + newTag
	inNew := "VKPROXY_IN_" + newTag
	fwd6New := "VKPROXY_FWD6_" + newTag
	in6New := "VKPROXY_IN6_" + newTag
	isoNew := "VKPROXY_ISO_" + newTag

	// Prepare fresh inactive IPv4 chains
	_ = runCmd("iptables", "-t", "nat", "-N", natNew)
	_ = runCmd("iptables", "-t", "nat", "-F", natNew)
	_ = runCmd("iptables", "-t", "filter", "-N", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-F", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-N", inNew)
	_ = runCmd("iptables", "-t", "filter", "-F", inNew)

	// Prepare fresh inactive mangle chain for UDP TPROXY (supports Dahua DMSS P2P, UltraViewer UDP 2112, VoIP/Games)
	mangleOK := (runCmd("iptables", "-t", "mangle", "-L", "PREROUTING") == nil)
	if mangleOK {
		_ = runCmd("iptables", "-t", "mangle", "-N", mangleNew)
		_ = runCmd("iptables", "-t", "mangle", "-F", mangleNew)
	}

	// Prepare fresh inactive IPv6 chains (prevents IPv6 & DNSv6 leaks!)
	ip6OK := (runCmd("ip6tables", "-t", "filter", "-L", "FORWARD") == nil)
	if ip6OK {
		_ = runCmd("ip6tables", "-t", "filter", "-N", fwd6New)
		_ = runCmd("ip6tables", "-t", "filter", "-F", fwd6New)
		_ = runCmd("ip6tables", "-t", "filter", "-N", in6New)
		_ = runCmd("ip6tables", "-t", "filter", "-F", in6New)
	}

	ebtOK := (runCmd("ebtables", "-t", "filter", "-L") == nil)
	if ebtOK {
		_ = runCmd("ebtables", "-t", "filter", "-N", isoNew, "-P", "RETURN")
		_ = runCmd("ebtables", "-t", "filter", "-F", isoNew)
	}

	hasActiveProxyOrKill := false
	hasAnyIsolated := false
	hasUDPProxy := false

	// On Mesh Node (AP Bridge mode), disable proxy firewall rules so Master owns all routing!
	meshIsNode := (s.cfg.Mesh.Role == "node")

	if s.cfg.Enabled && !meshIsNode {
		// =========================================================================
		// PHASE 1 OF NAT: DNS INTERCEPTION (MUST BE BEFORE "-d lanIP -j RETURN"!)
		// Captures BOTH queries to 192.168.2.1:53 (router DNS) AND external x.x.x.x:53!
		// =========================================================================
		for _, dev := range s.cfg.Devices {
			mac := strings.ToUpper(strings.TrimSpace(dev.MAC))
			if mac == "" {
				continue
			}
			switch dev.Mode {
			case "proxy":
				if dev.Slot <= 0 {
					continue
				}
				dnsPort := fmt.Sprintf("%d", BaseDNSPort+dev.Slot)
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", dnsPort)
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", dnsPort)
			case "direct", "block":
				// Direct & blocked devices bypass DefaultMode proxy NAT (blocked devices are dropped in filter below)
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
			}
			// case "default": intentionally fall through to DefaultMode rules below!
		}

		// Default policy DNS interception for unassigned & Mode="default" devices
		if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID != "" {
			_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultDNS))
			_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultDNS))
		}

		// =========================================================================
		// PHASE 2 OF NAT: LOCAL ROUTER / MULTICAST / BROADCAST BYPASS
		// (Port 53 for proxied devices was ALREADY redirected above!)
		// =========================================================================
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", lanIP, "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "127.0.0.0/8", "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "224.0.0.0/4", "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "255.255.255.255/32", "-j", "RETURN")

		// =========================================================================
		// PHASE 3: PER-DEVICE TCP REDIRECT, KILL-SWITCH, IPv6 BLOCK, WEBRTC, ISOLATION
		// =========================================================================
		for _, dev := range s.cfg.Devices {
			mac := strings.ToUpper(strings.TrimSpace(dev.MAC))
			if mac == "" {
				continue
			}

			// 1. Per-device L2/L3 Isolation (applies in ALL modes including "default")
			if dev.Isolate {
				hasAnyIsolated = true
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-o", "br0", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-d", lanSubnet, "-j", "DROP")
				if ebtOK && br0MAC != "" {
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-s", mac, "-d", br0MAC, "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-s", br0MAC, "-d", mac, "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-s", mac, "-p", "ARP", "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-d", mac, "-p", "ARP", "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-s", mac, "-p", "IPv4", "--ip-proto", "udp", "--ip-dport", "67:68", "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-d", mac, "-p", "IPv4", "--ip-proto", "udp", "--ip-dport", "67:68", "-j", "ACCEPT")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-s", mac, "-j", "DROP")
					_ = runCmd("ebtables", "-t", "filter", "-A", isoNew, "-d", mac, "-j", "DROP")
				}
				if dev.BlockAdminUI {
					_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-m", "multiport", "--dports", "80,443,22,23,7681,18443", "-j", "DROP")
				}
			} else if dev.BlockAdminUI {
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-m", "multiport", "--dports", "80,443,22,23,7681,18443", "-j", "DROP")
			}

			// 2. Per-device WebRTC Leak Protection (fast REJECT prevents 2-4s browser/app stall on Wi-Fi)
			if dev.BlockWebRTC || s.cfg.GlobalBlockWebRTC {
				addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309,443"}, "icmp-port-unreachable")
				addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309"}, "tcp-reset")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "1900,5353", "-j", "DROP")
			}

			// 3. Per-device Mode: proxy / block / direct / default
			switch dev.Mode {
			case "proxy":
				if dev.Slot <= 0 {
					continue
				}
				hasActiveProxyOrKill = true
				redirPort := fmt.Sprintf("%d", BaseRedirPort+dev.Slot)

				if !dev.Isolate {
					_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-d", lanSubnet, "-j", "RETURN")
				}
				// Redirect all external TCP (including HTTPS, DoH, DoT 853) to this device's dedicated Xray inbound
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-j", "REDIRECT", "--to-ports", redirPort)

				// Block any un-redirected DNS to local dnsmasq (port 53) & ALL IPv6/DNSv6 leaks
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "DROP")
				if ip6OK {
					addFastBlockRule("ip6tables", []string{"-t", "filter", "-A", fwd6New, "-m", "mac", "--mac-source", mac}, "icmp6-adm-prohibited")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "853", "-j", "DROP")
				}
				// Always fast-reject QUIC (UDP 443) & DoQ (UDP 853) BEFORE Kill-Switch DROP so iOS/Android
				// immediately switch to TCP HTTPS in <1ms instead of freezing 3-5 seconds on Wi-Fi!
				addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "443,853", "!", "-o", "br0"}, "icmp-port-unreachable")
				if dev.KillSwitch {
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "!", "-o", "br0", "-j", "DROP")
				} else {
					// Even if Kill-Switch unchecked, never allow direct UDP/53, DoT/853 leak!
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "!", "-o", "br0", "-j", "DROP")
					addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "853", "!", "-o", "br0"}, "tcp-reset")
					// Keep this device independent of DefaultMode catch-all rules below
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
				}

			case "block":
				hasActiveProxyOrKill = true
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "!", "-o", "br0", "-j", "DROP")
				if ip6OK {
					_ = runCmd("ip6tables", "-t", "filter", "-A", fwd6New, "-m", "mac", "--mac-source", mac, "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "DROP")
				}

			case "direct":
				// Explicit direct device: skip all DefaultMode catch-all rules below!
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
				if ip6OK {
					_ = runCmd("ip6tables", "-t", "filter", "-A", fwd6New, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
				}
			}
			// case "default": intentionally falls through to DefaultMode below!
		}

		// Global WebRTC block for unassigned & Mode="default" devices if enabled
		if s.cfg.GlobalBlockWebRTC {
			addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309"}, "icmp-port-unreachable")
			addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-p", "tcp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309"}, "tcp-reset")
		}

		// Default policy for unassigned & Mode="default" devices
		switch s.cfg.DefaultMode {
		case "proxy":
			if s.cfg.DefaultNodeID != "" {
				hasActiveProxyOrKill = true
				hasUDPProxy = true
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", lanSubnet, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "tcp", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultRedir))
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-p", "udp", "--dport", "53", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-p", "tcp", "--dport", "53", "-j", "DROP")
				// Fast-reject QUIC (UDP 443) & DoQ (UDP 853) so Wi-Fi devices never freeze waiting for HTTP/3 timeout!
				addFastBlockRule("iptables", []string{"-t", "filter", "-A", fwdNew, "-p", "udp", "-m", "multiport", "--dports", "443,853", "!", "-o", "br0"}, "icmp-port-unreachable")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "!", "-o", "br0", "-j", "DROP")
				if ip6OK {
					addFastBlockRule("ip6tables", []string{"-t", "filter", "-A", fwd6New}, "icmp6-adm-prohibited")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-p", "udp", "--dport", "53", "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-p", "tcp", "--dport", "53", "-j", "DROP")
					_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-p", "tcp", "--dport", "853", "-j", "DROP")
				}
			}
		case "block":
			hasActiveProxyOrKill = true
			_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-p", "udp", "--dport", "53", "-j", "DROP")
			_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-p", "tcp", "--dport", "53", "-j", "DROP")
			_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "!", "-o", "br0", "-j", "DROP")
			if ip6OK {
				_ = runCmd("ip6tables", "-t", "filter", "-A", fwd6New, "-j", "DROP")
				_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-p", "udp", "--dport", "53", "-j", "DROP")
				_ = runCmd("ip6tables", "-t", "filter", "-A", in6New, "-p", "tcp", "--dport", "53", "-j", "DROP")
			}
		}

		// =========================================================================
		// PHASE 4: MANGLE UDP TPROXY (DMSS P2P Camera, UltraViewer UDP 2112, etc.)
		// NEVER touches UDP 53 (DNS stays on zero-leak DoH proxy), QUIC 443, DoQ 853, DHCP, or LAN!
		// =========================================================================
		if mangleOK {
			for _, dev := range s.cfg.Devices {
				if dev.Mode == "proxy" && dev.Slot > 0 {
					hasUDPProxy = true
					break
				}
			}
			if hasUDPProxy && ensureTProxyRouting(true) {
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-d", lanIP, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-d", lanSubnet, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-d", "127.0.0.0/8", "-j", "RETURN")
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-d", "224.0.0.0/4", "-j", "RETURN")
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-d", "255.255.255.255/32", "-j", "RETURN")
				_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-p", "udp", "-m", "multiport", "--dports", "53,67,68,443,853", "-j", "RETURN")

				for _, dev := range s.cfg.Devices {
					mac := strings.ToUpper(strings.TrimSpace(dev.MAC))
					if mac == "" {
						continue
					}
					if dev.BlockWebRTC || s.cfg.GlobalBlockWebRTC {
						_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309", "-j", "RETURN")
					}
					switch dev.Mode {
					case "direct", "block":
						_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
					case "proxy":
						if dev.Slot > 0 {
							udpPort := fmt.Sprintf("%d", BaseUDPTProxyPort+dev.Slot)
							_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-j", "TPROXY", "--on-port", udpPort, "--tproxy-mark", "1/1")
						}
					}
				}

				if s.cfg.GlobalBlockWebRTC {
					_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309", "-j", "RETURN")
				}
				if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID != "" {
					_ = runCmd("iptables", "-t", "mangle", "-A", mangleNew, "-p", "udp", "-j", "TPROXY", "--on-port", fmt.Sprintf("%d", DefaultUDPTProxy), "--tproxy-mark", "1/1")
				}
			} else {
				ensureTProxyRouting(false)
			}
		}
	} else {
		ensureTProxyRouting(false)
	}

	// Ensure hw_nat cannot bypass Kill-Switch/REDIRECT
	ensureNoHWNatBypass(hasActiveProxyOrKill || hasAnyIsolated)

	// ATOMIC SWAP: Insert new chain jumps at position 1 FIRST, then remove old jumps!
	_ = runCmd("iptables", "-t", "filter", "-I", "FORWARD", "1", "-i", "br0", "-j", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-I", "INPUT", "1", "-i", "br0", "-j", inNew)
	_ = runCmd("iptables", "-t", "nat", "-I", "PREROUTING", "1", "-i", "br0", "-j", natNew)
	if mangleOK {
		// Only send UDP packets into TPROXY mangle chain so high-rate Wi-Fi TCP packets bypass per-packet mangle overhead!
		_ = runCmd("iptables", "-t", "mangle", "-I", "PREROUTING", "1", "-i", "br0", "-p", "udp", "-j", mangleNew)
		// Clamp TCP MSS to PMTU on outbound WAN traffic to prevent Wi-Fi/4G VPN MTU fragmentation stalls
		if runCmd("iptables", "-t", "mangle", "-C", "POSTROUTING", "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu") != nil {
			_ = runCmd("iptables", "-t", "mangle", "-I", "POSTROUTING", "1", "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu")
		}
	}
	if ip6OK {
		_ = runCmd("ip6tables", "-t", "filter", "-I", "FORWARD", "1", "-i", "br0", "-j", fwd6New)
		_ = runCmd("ip6tables", "-t", "filter", "-I", "INPUT", "1", "-i", "br0", "-j", in6New)
	}
	if ebtOK {
		_ = runCmd("ebtables", "-t", "filter", "-I", "FORWARD", "1", "-j", isoNew)
	}

	// Remove old chain jumps & delete old chains
	if oldTag != "" {
		oldNat := "VKPROXY_NAT_" + oldTag
		oldMangle := "VKPROXY_MANGLE_" + oldTag
		oldFwd := "VKPROXY_FWD_" + oldTag
		oldIn := "VKPROXY_IN_" + oldTag
		oldFwd6 := "VKPROXY_FWD6_" + oldTag
		oldIn6 := "VKPROXY_IN6_" + oldTag
		oldIso := "VKPROXY_ISO_" + oldTag

		for runCmd("iptables", "-t", "nat", "-D", "PREROUTING", "-i", "br0", "-j", oldNat) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "FORWARD", "-i", "br0", "-j", oldFwd) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "INPUT", "-i", "br0", "-j", oldIn) == nil {
		}
		_ = runCmd("iptables", "-t", "nat", "-F", oldNat)
		_ = runCmd("iptables", "-t", "nat", "-X", oldNat)
		_ = runCmd("iptables", "-t", "filter", "-F", oldFwd)
		_ = runCmd("iptables", "-t", "filter", "-X", oldFwd)
		_ = runCmd("iptables", "-t", "filter", "-F", oldIn)
		_ = runCmd("iptables", "-t", "filter", "-X", oldIn)

		if mangleOK {
			for runCmd("iptables", "-t", "mangle", "-D", "PREROUTING", "-i", "br0", "-p", "udp", "-j", oldMangle) == nil {
			}
			for runCmd("iptables", "-t", "mangle", "-D", "PREROUTING", "-i", "br0", "-j", oldMangle) == nil {
			}
			_ = runCmd("iptables", "-t", "mangle", "-F", oldMangle)
			_ = runCmd("iptables", "-t", "mangle", "-X", oldMangle)
		}

		if ip6OK {
			for runCmd("ip6tables", "-t", "filter", "-D", "FORWARD", "-i", "br0", "-j", oldFwd6) == nil {
			}
			for runCmd("ip6tables", "-t", "filter", "-D", "INPUT", "-i", "br0", "-j", oldIn6) == nil {
			}
			_ = runCmd("ip6tables", "-t", "filter", "-F", oldFwd6)
			_ = runCmd("ip6tables", "-t", "filter", "-X", oldFwd6)
			_ = runCmd("ip6tables", "-t", "filter", "-F", oldIn6)
			_ = runCmd("ip6tables", "-t", "filter", "-X", oldIn6)
		}

		if ebtOK {
			for runCmd("ebtables", "-t", "filter", "-D", "FORWARD", "-j", oldIso) == nil {
			}
			_ = runCmd("ebtables", "-t", "filter", "-F", oldIso)
			_ = runCmd("ebtables", "-t", "filter", "-X", oldIso)
		}
	}

	s.activeFWTag = newTag

	// Wi-Fi driver-level AP Isolation: ONLY invoke iwpriv when state actually changes
	// to avoid micro-stutters on MTK Wi-Fi TX queues during firewall refreshes!
	apIsoVal := "0"
	if s.cfg.Enabled && !meshIsNode && (s.cfg.GlobalAPIsolation || hasAnyIsolated) {
		apIsoVal = "1"
	}
	if s.lastAPIsoVal != apIsoVal {
		_ = runCmd("iwpriv", "ra0", "set", "NoForwarding="+apIsoVal)
		_ = runCmd("iwpriv", "rai0", "set", "NoForwarding="+apIsoVal)
		s.lastAPIsoVal = apIsoVal
	}

	return nil
}

func clearAllVKFirewall() {
	for _, tag := range []string{"A", "B"} {
		natC := "VKPROXY_NAT_" + tag
		mangleC := "VKPROXY_MANGLE_" + tag
		fwdC := "VKPROXY_FWD_" + tag
		inC := "VKPROXY_IN_" + tag
		fwd6C := "VKPROXY_FWD6_" + tag
		in6C := "VKPROXY_IN6_" + tag
		isoC := "VKPROXY_ISO_" + tag
		for runCmd("iptables", "-t", "nat", "-D", "PREROUTING", "-i", "br0", "-j", natC) == nil {
		}
		for runCmd("iptables", "-t", "mangle", "-D", "PREROUTING", "-i", "br0", "-p", "udp", "-j", mangleC) == nil {
		}
		for runCmd("iptables", "-t", "mangle", "-D", "PREROUTING", "-i", "br0", "-j", mangleC) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "FORWARD", "-i", "br0", "-j", fwdC) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "INPUT", "-i", "br0", "-j", inC) == nil {
		}
		_ = runCmd("iptables", "-t", "nat", "-F", natC)
		_ = runCmd("iptables", "-t", "nat", "-X", natC)
		_ = runCmd("iptables", "-t", "mangle", "-F", mangleC)
		_ = runCmd("iptables", "-t", "mangle", "-X", mangleC)
		_ = runCmd("iptables", "-t", "filter", "-F", fwdC)
		_ = runCmd("iptables", "-t", "filter", "-X", fwdC)
		_ = runCmd("iptables", "-t", "filter", "-F", inC)
		_ = runCmd("iptables", "-t", "filter", "-X", inC)

		for runCmd("ip6tables", "-t", "filter", "-D", "FORWARD", "-i", "br0", "-j", fwd6C) == nil {
		}
		for runCmd("ip6tables", "-t", "filter", "-D", "INPUT", "-i", "br0", "-j", in6C) == nil {
		}
		_ = runCmd("ip6tables", "-t", "filter", "-F", fwd6C)
		_ = runCmd("ip6tables", "-t", "filter", "-X", fwd6C)
		_ = runCmd("ip6tables", "-t", "filter", "-F", in6C)
		_ = runCmd("ip6tables", "-t", "filter", "-X", in6C)

		for runCmd("ebtables", "-t", "filter", "-D", "FORWARD", "-j", isoC) == nil {
		}
		_ = runCmd("ebtables", "-t", "filter", "-F", isoC)
		_ = runCmd("ebtables", "-t", "filter", "-X", isoC)
	}
	ensureTProxyRouting(false)
	_ = os.Remove("/tmp/vkproxy/active")
	_ = runCmd("iwpriv", "ra0", "set", "NoForwarding=0")
	_ = runCmd("iwpriv", "rai0", "set", "NoForwarding=0")
}
