package main

import (
	"bufio"
	"os"
	"sort"
	"strings"
)

func normalizeMAC(mac string) string {
	mac = strings.ToUpper(strings.TrimSpace(mac))
	mac = strings.ReplaceAll(mac, "-", ":")
	return mac
}

func (s *AppState) allocateSlotLocked(mac string) int {
	used := map[int]bool{}
	for _, d := range s.cfg.Devices {
		if normalizeMAC(d.MAC) == mac && d.Slot > 0 {
			return d.Slot
		}
		if d.Slot > 0 {
			used[d.Slot] = true
		}
	}
	for slot := 1; slot <= 200; slot++ {
		if !used[slot] {
			return slot
		}
	}
	return 1
}

// discoverLiveDevicesLocked merges /tmp/dnsmasq.leases, /proc/net/arp, and configured DeviceRules.
func (s *AppState) discoverLiveDevicesLocked() []LiveDevice {
	byMAC := map[string]*LiveDevice{}

	// 1. Load configured devices first
	nodeNames := map[string]string{}
	for _, n := range s.cfg.Nodes {
		nodeNames[n.ID] = n.Name
	}

	for _, d := range s.cfg.Devices {
		mac := normalizeMAC(d.MAC)
		if mac == "" {
			continue
		}
		mode := d.Mode
		if mode == "" {
			mode = "default"
		}
		byMAC[mac] = &LiveDevice{
			MAC:          mac,
			IP:           d.LastIP,
			Hostname:     d.Name,
			Online:       false,
			Slot:         d.Slot,
			Mode:         mode,
			NodeID:       d.NodeID,
			NodeName:     nodeNames[d.NodeID],
			KillSwitch:   d.KillSwitch,
			BlockWebRTC:  d.BlockWebRTC,
			Isolate:      d.Isolate,
			BlockAdminUI: d.BlockAdminUI,
		}
	}

	// 2. Read DHCP leases (/tmp/dnsmasq.leases): <expiry> <mac> <ip> <hostname> <client-id>
	if f, err := os.Open("/tmp/dnsmasq.leases"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 {
				continue
			}
			mac := normalizeMAC(fields[1])
			ip := fields[2]
			host := fields[3]
			if host == "*" {
				host = ""
			}
			ld, ok := byMAC[mac]
			if !ok {
				ld = &LiveDevice{
					MAC:        mac,
					Mode:       "default",
					KillSwitch: true,
				}
				byMAC[mac] = ld
			}
			ld.IP = ip
			if ld.Hostname == "" && host != "" {
				ld.Hostname = host
			}
		}
		_ = f.Close()
	}

	// 3. Read ARP table (/proc/net/arp): IP HWType Flags MAC Mask Device
	if f, err := os.Open("/proc/net/arp"); err == nil {
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) < 6 {
				continue
			}
			ip := fields[0]
			flags := fields[2]
			mac := normalizeMAC(fields[3])
			dev := fields[5]
			if dev != "br0" || mac == "00:00:00:00:00:00" || mac == "" {
				continue
			}
			ld, ok := byMAC[mac]
			if !ok {
				ld = &LiveDevice{
					MAC:        mac,
					Mode:       "default",
					KillSwitch: true,
				}
				byMAC[mac] = ld
			}
			ld.IP = ip
			if flags != "0x0" {
				ld.Online = true
			}
		}
		_ = f.Close()
	}

	result := make([]LiveDevice, 0, len(byMAC))
	for _, ld := range byMAC {
		if ld.Hostname == "" {
			ld.Hostname = "Thiết bị " + ld.IP
		}
		result = append(result, *ld)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Online != result[j].Online {
			return result[i].Online
		}
		if (result[i].Mode == "proxy") != (result[j].Mode == "proxy") {
			return result[i].Mode == "proxy"
		}
		return result[i].IP < result[j].IP
	})
	return result
}
