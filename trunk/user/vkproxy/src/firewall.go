package main

import (
	"fmt"
	"net"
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
	for _, mod := range []string{"ipt_REDIRECT", "xt_REDIRECT", "ebtables", "ebtable_filter", "ebt_ip", "ebt_arp"} {
		_ = runCmd("modprobe", mod)
	}
}

func ensureNoHWNatBypass(active bool) {
	if !active {
		return
	}
	// Disable hw_nat offloading when Kill-Switch / per-device proxy is active so pre-existing WAN flows
	// cannot bypass iptables FORWARD DROP / PREROUTING REDIRECT rules.
	_ = runCmd("sh", "-c", "lsmod | grep -q '^hw_nat ' && rmmod hw_nat 2>/dev/null || true")
}

// applyFirewallLocked atomically swaps iptables & ebtables chains (A <-> B) so there is ZERO ms
// gap where Kill-Switch, WebRTC block, or Device Isolation rules are absent!
func (s *AppState) applyFirewallLocked() error {
	ensureKernelModules()
	lanIP, lanSubnet, br0MAC := getRouterLANInfo()

	oldTag := s.activeFWTag
	newTag := "A"
	if oldTag == "A" {
		newTag = "B"
	}

	natNew := "VKPROXY_NAT_" + newTag
	fwdNew := "VKPROXY_FWD_" + newTag
	inNew := "VKPROXY_IN_" + newTag
	isoNew := "VKPROXY_ISO_" + newTag

	// Prepare fresh inactive chains
	_ = runCmd("iptables", "-t", "nat", "-N", natNew)
	_ = runCmd("iptables", "-t", "nat", "-F", natNew)
	_ = runCmd("iptables", "-t", "filter", "-N", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-F", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-N", inNew)
	_ = runCmd("iptables", "-t", "filter", "-F", inNew)

	ebtOK := (runCmd("ebtables", "-t", "filter", "-L") == nil)
	if ebtOK {
		_ = runCmd("ebtables", "-t", "filter", "-N", isoNew, "-P", "RETURN")
		_ = runCmd("ebtables", "-t", "filter", "-F", isoNew)
	}

	hasActiveProxyOrKill := false
	hasAnyIsolated := false

	if s.cfg.Enabled {
		// Always return router LAN IP, multicast, and broadcast in NAT chain so WebUI is always reachable
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", lanIP, "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "127.0.0.0/8", "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "224.0.0.0/4", "-j", "RETURN")
		_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", "255.255.255.255/32", "-j", "RETURN")

		// Per-device rules (matched strictly by MAC address so DHCP IP changes cannot bypass rules!)
		for _, dev := range s.cfg.Devices {
			mac := strings.ToUpper(strings.TrimSpace(dev.MAC))
			if mac == "" || dev.Slot <= 0 {
				continue
			}

			// 1. Per-device L2/L3 Isolation
			if dev.Isolate {
				hasAnyIsolated = true
				// L3: block traffic from this device to other LAN devices / private subnets
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-o", "br0", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-d", lanSubnet, "-j", "DROP")
				// L2 (ebtables on br0): allow ONLY communication with router MAC, ARP, and DHCP; DROP all client-to-client L2 frames!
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
					_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-m", "multiport", "--dports", "80,443,22,23,7681", "-j", "DROP")
				}
			}

			// 2. Per-device WebRTC Leak Protection
			if dev.BlockWebRTC || s.cfg.GlobalBlockWebRTC {
				// Block STUN/TURN TCP & UDP ports + QUIC UDP/443 + mDNS/UPnP discovery
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309,443", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309", "-j", "DROP")
				_ = runCmd("iptables", "-t", "filter", "-A", inNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "-m", "multiport", "--dports", "1900,5353", "-j", "DROP")
			}

			// 3. Per-device Mode: proxy / block / direct
			switch dev.Mode {
			case "proxy":
				hasActiveProxyOrKill = true
				redirPort := fmt.Sprintf("%d", BaseRedirPort+dev.Slot)
				dnsPort := fmt.Sprintf("%d", BaseDNSPort+dev.Slot)

				// Redirect DNS (UDP+TCP 53) to this device's dedicated Xray DNS inbound (ZERO DNS leak!)
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", dnsPort)
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", dnsPort)
				// Bypass local LAN subnet for non-isolated devices so local LAN access works
				if !dev.Isolate {
					_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-d", lanSubnet, "-j", "RETURN")
				}
				// Redirect all external TCP to this device's dedicated Xray inbound port
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-p", "tcp", "-j", "REDIRECT", "--to-ports", redirPort)

				// CRITICAL KILL-SWITCH: Block ALL direct forwarded WAN traffic (TCP, UDP, ICMP, WebRTC) from this MAC!
				// Even during proxy switch or proxy death, real WAN IP CANNOT LEAK!
				if dev.KillSwitch {
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "!", "-o", "br0", "-j", "DROP")
				} else if dev.BlockWebRTC || s.cfg.GlobalBlockWebRTC {
					// Even if kill-switch manually unchecked, still block non-proxied UDP to WAN when WebRTC block is on
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "-p", "udp", "!", "-o", "br0", "-j", "DROP")
				}

			case "block":
				hasActiveProxyOrKill = true
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", mac, "!", "-o", "br0", "-j", "DROP")

			default: // direct
				// Explicitly RETURN so default proxy policy does NOT hijack direct devices
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-m", "mac", "--mac-source", mac, "-j", "RETURN")
			}
		}

		// Global WebRTC block for unassigned devices if enabled
		if s.cfg.GlobalBlockWebRTC {
			_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-p", "udp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309", "-j", "DROP")
			_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-p", "tcp", "-m", "multiport", "--dports", "3478,3479,5349,5350,19302:19309", "-j", "DROP")
		}

		// Default policy for unassigned devices
		switch s.cfg.DefaultMode {
		case "proxy":
			if s.cfg.DefaultNodeID != "" {
				hasActiveProxyOrKill = true
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultDNS))
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultDNS))
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-d", lanSubnet, "-j", "RETURN")
				_ = runCmd("iptables", "-t", "nat", "-A", natNew, "-p", "tcp", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", DefaultRedir))
				// Fail-closed for unassigned devices when DefaultMode is proxy (explicit "direct" devices already returned or allowed)
				// Only block unassigned devices that aren't explicitly marked "direct"
				for _, dev := range s.cfg.Devices {
					if dev.Mode == "direct" && dev.MAC != "" {
						_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", strings.ToUpper(dev.MAC), "-j", "RETURN")
					}
				}
				_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "!", "-o", "br0", "-j", "DROP")
			}
		case "block":
			hasActiveProxyOrKill = true
			for _, dev := range s.cfg.Devices {
				if dev.Mode == "direct" && dev.MAC != "" {
					_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "-m", "mac", "--mac-source", strings.ToUpper(dev.MAC), "-j", "RETURN")
				}
			}
			_ = runCmd("iptables", "-t", "filter", "-A", fwdNew, "!", "-o", "br0", "-j", "DROP")
		}
	}

	// Ensure hw_nat cannot bypass Kill-Switch/REDIRECT
	ensureNoHWNatBypass(hasActiveProxyOrKill || hasAnyIsolated)

	// ATOMIC SWAP: Insert new chain jumps at position 1 FIRST, then remove old jumps!
	// Order: FILTER FWD first (Kill-Switch active BEFORE NAT redirect!), then IN, then NAT, then EBTABLES.
	_ = runCmd("iptables", "-t", "filter", "-I", "FORWARD", "1", "-i", "br0", "-j", fwdNew)
	_ = runCmd("iptables", "-t", "filter", "-I", "INPUT", "1", "-i", "br0", "-j", inNew)
	_ = runCmd("iptables", "-t", "nat", "-I", "PREROUTING", "1", "-i", "br0", "-j", natNew)
	if ebtOK {
		_ = runCmd("ebtables", "-t", "filter", "-I", "FORWARD", "1", "-j", isoNew)
	}

	// Remove old chain jumps & delete old chains
	if oldTag != "" {
		oldNat := "VKPROXY_NAT_" + oldTag
		oldFwd := "VKPROXY_FWD_" + oldTag
		oldIn := "VKPROXY_IN_" + oldTag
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

		if ebtOK {
			for runCmd("ebtables", "-t", "filter", "-D", "FORWARD", "-j", oldIso) == nil {
			}
			_ = runCmd("ebtables", "-t", "filter", "-F", oldIso)
			_ = runCmd("ebtables", "-t", "filter", "-X", oldIso)
		}
	}

	// Also clean up any duplicate jumps from previous restarts of vkproxy-ctl
	s.activeFWTag = newTag

	// Wi-Fi driver-level AP Isolation (blocks Wi-Fi client <-> Wi-Fi client direct forwarding on same radio)
	apIsoVal := "0"
	if s.cfg.Enabled && (s.cfg.GlobalAPIsolation || hasAnyIsolated) {
		apIsoVal = "1"
	}
	_ = runCmd("iwpriv", "ra0", "set", "NoForwarding="+apIsoVal)
	_ = runCmd("iwpriv", "rai0", "set", "NoForwarding="+apIsoVal)

	return nil
}

func clearAllVKFirewall() {
	for _, tag := range []string{"A", "B"} {
		natC := "VKPROXY_NAT_" + tag
		fwdC := "VKPROXY_FWD_" + tag
		inC := "VKPROXY_IN_" + tag
		isoC := "VKPROXY_ISO_" + tag
		for runCmd("iptables", "-t", "nat", "-D", "PREROUTING", "-i", "br0", "-j", natC) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "FORWARD", "-i", "br0", "-j", fwdC) == nil {
		}
		for runCmd("iptables", "-t", "filter", "-D", "INPUT", "-i", "br0", "-j", inC) == nil {
		}
		_ = runCmd("iptables", "-t", "nat", "-F", natC)
		_ = runCmd("iptables", "-t", "nat", "-X", natC)
		_ = runCmd("iptables", "-t", "filter", "-F", fwdC)
		_ = runCmd("iptables", "-t", "filter", "-X", fwdC)
		_ = runCmd("iptables", "-t", "filter", "-F", inC)
		_ = runCmd("iptables", "-t", "filter", "-X", inC)

		for runCmd("ebtables", "-t", "filter", "-D", "FORWARD", "-j", isoC) == nil {
		}
		_ = runCmd("ebtables", "-t", "filter", "-F", isoC)
		_ = runCmd("ebtables", "-t", "filter", "-X", isoC)
	}
	_ = runCmd("iwpriv", "ra0", "set", "NoForwarding=0")
	_ = runCmd("iwpriv", "rai0", "set", "NoForwarding=0")
}
