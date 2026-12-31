package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	reMacAddr  = regexp.MustCompile(`(?i)([0-9a-f]{2}:){5}[0-9a-f]{2}`)
	reNegRSSI  = regexp.MustCompile(`-(\d{2})\b`)
)

// VanKhanh Proprietary Mesh (VK-Mesh)
// Strictly enforces matching ROM_MESH_MAGIC + ROM_MESH_VER + HMAC-SHA256 MeshKey
// so foreign routers or different ROM versions are completely rejected!

func deriveMeshSecret(meshKey string) []byte {
	h := sha256.Sum256([]byte(MeshROMMagic + "|" + MeshROMVersion + "|" + meshKey))
	return h[:]
}

func deriveBackhaulCreds(meshKey string) (ssid string, psk string) {
	sec := deriveMeshSecret(meshKey)
	sHex := hex.EncodeToString(sec)
	ssid = "VKMESH_" + strings.ToUpper(sHex[:8])
	pHash := sha256.Sum256([]byte("BACKHAUL_PSK|" + sHex))
	psk = hex.EncodeToString(pHash[:])[:24]
	return ssid, psk
}

func signMeshMsg(meshKey, payload string) string {
	mac := hmac.New(sha256.New, deriveMeshSecret(meshKey))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyMeshSig(meshKey, romMagic, romVer, payload, sig string) error {
	if romMagic != MeshROMMagic || romVer != MeshROMVersion {
		return fmt.Errorf("Thiết bị không tương thích với hệ thống Mesh này")
	}
	expected := signMeshMsg(meshKey, payload)
	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return fmt.Errorf("Sai mật khẩu ghép nối Mesh")
	}
	return nil
}

type MeshWiFiSync struct {
	RTSSID      string `json:"rt_ssid"`
	RTAuthMode  string `json:"rt_auth_mode"`
	RTCrypto    string `json:"rt_crypto"`
	RTPSK       string `json:"rt_wpa_psk"`
	WLSSID      string `json:"wl_ssid"`
	WLAuthMode  string `json:"wl_auth_mode"`
	WLCrypto    string `json:"wl_crypto"`
	WLPSK       string `json:"wl_wpa_psk"`
	RoamingRSSI int    `json:"roaming_rssi"`
}

type MeshPacket struct {
	ROMMagic   string           `json:"rom_magic"`
	ROMVersion string           `json:"rom_version"`
	MAC        string           `json:"mac"`
	Name       string           `json:"name"`
	Backhaul   string           `json:"backhaul"`
	Timestamp  int64            `json:"timestamp"`
	Sig        string           `json:"sig"`
	WiFi       *MeshWiFiSync    `json:"wifi,omitempty"`
	Clients    []MeshClientInfo `json:"clients,omitempty"`
}

// collectLocalMeshClients gathers all Wi-Fi (2.4G / 5G + RSSI) and wired LAN clients
// currently attached directly to THIS router (works on both Master and Mesh Nodes).
func collectLocalMeshClients() []MeshClientInfo {
	byMAC := map[string]*MeshClientInfo{}
	selfMAC := getLocalRouterMAC()

	// 1. Collect Wi-Fi associated stations via iwpriv <iface> get_mac_table
	wifiIfaces := []struct {
		name string
		band string
	}{
		{"rai0", "Wi-Fi 5G"},
		{"rai1", "Wi-Fi 5G"},
		{"rax0", "Wi-Fi 5G"},
		{"rax1", "Wi-Fi 5G"},
		{"ra0", "Wi-Fi 2.4G"},
		{"ra1", "Wi-Fi 2.4G"},
	}

	for _, wif := range wifiIfaces {
		if _, err := os.Stat("/sys/class/net/" + wif.name); err != nil {
			continue
		}
		out := runCmdOut("iwpriv", wif.name, "get_mac_table")
		if out == "" {
			continue
		}
		for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
			macMatch := reMacAddr.FindString(line)
			if macMatch == "" {
				continue
			}
			mac := normalizeMAC(macMatch)
			if mac == "" || mac == selfMAC || mac == "00:00:00:00:00:00" || mac == "FF:FF:FF:FF:FF:FF" {
				continue
			}
			rssi := 0
			if rm := reNegRSSI.FindStringSubmatch(line); len(rm) >= 2 {
				if v, err := strconv.Atoi(rm[1]); err == nil && v >= 15 && v <= 99 {
					rssi = -v
				}
			}
			byMAC[mac] = &MeshClientInfo{
				MAC:   mac,
				Band:  wif.band,
				RSSI:  rssi,
				Iface: wif.name,
			}
		}
	}

	// 2. Supplement via brctl showmacs br0 (catches wired LAN clients & Wi-Fi drivers with non-standard iwpriv output)
	portToIface := map[int]string{}
	if entries, err := os.ReadDir("/sys/class/net/br0/brif"); err == nil {
		for _, e := range entries {
			ifName := e.Name()
			pRaw, err := os.ReadFile(filepath.Join("/sys/class/net/br0/brif", ifName, "port_no"))
			if err != nil {
				continue
			}
			pStr := strings.TrimSpace(string(pRaw))
			pNum, err := strconv.ParseInt(pStr, 0, 32)
			if err == nil {
				portToIface[int(pNum)] = ifName
			}
		}
	}

	if brOut := runCmdOut("brctl", "showmacs", "br0"); brOut != "" {
		for _, line := range strings.Split(brOut, "\n") {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			pNo, err := strconv.Atoi(fields[0])
			if err != nil {
				continue
			}
			mac := normalizeMAC(fields[1])
			isLocal := strings.EqualFold(fields[2], "yes")
			if isLocal || len(mac) != 17 || mac == selfMAC || mac == "00:00:00:00:00:00" {
				continue
			}
			if _, exists := byMAC[mac]; exists {
				continue
			}
			ifName := portToIface[pNo]
			// Skip wireless backhaul AP-client / guest backhaul interfaces
			if strings.HasPrefix(ifName, "apcli") || strings.HasPrefix(ifName, "wds") {
				continue
			}
			band := "Dây LAN"
			switch {
			case strings.HasPrefix(ifName, "rai") || strings.HasPrefix(ifName, "rax"):
				band = "Wi-Fi 5G"
			case strings.HasPrefix(ifName, "ra"):
				band = "Wi-Fi 2.4G"
			case ifName == "":
				continue
			}
			byMAC[mac] = &MeshClientInfo{
				MAC:   mac,
				Band:  band,
				RSSI:  0,
				Iface: ifName,
			}
		}
	}

	list := make([]MeshClientInfo, 0, len(byMAC))
	for _, c := range byMAC {
		list = append(list, *c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].MAC < list[j].MAC })
	return list
}

// buildMeshTopologyLocked merges live DHCP/ARP/VPN device info with Master & Peer client tables
// so the WebUI can render an exact Mesh Topology diagram and show which Mesh unit each client belongs to.
func (s *AppState) buildMeshTopologyLocked() (masterClients []MeshClientInfo, peers []MeshPeer, allClients []MeshClientInfo) {
	liveDevs := s.discoverLiveDevicesLocked()
	liveByMAC := map[string]LiveDevice{}
	for _, d := range liveDevs {
		liveByMAC[normalizeMAC(d.MAC)] = d
	}

	nodeNames := map[string]string{}
	for _, n := range s.cfg.Nodes {
		nodeNames[n.ID] = n.Name
	}

	enrich := func(c MeshClientInfo, nodeMAC, nodeName, nodeRole string) MeshClientInfo {
		c.MAC = normalizeMAC(c.MAC)
		c.NodeMAC = nodeMAC
		c.NodeName = nodeName
		c.NodeRole = nodeRole
		if ld, ok := liveByMAC[c.MAC]; ok {
			c.IP = ld.IP
			c.Hostname = ld.Hostname
			c.ProxyMode = ld.Mode
			switch ld.Mode {
			case "proxy":
				if nm := nodeNames[ld.NodeID]; nm != "" {
					c.ProxyLabel = "Proxy: " + nm
				} else {
					c.ProxyLabel = "Proxy riêng"
				}
			case "direct":
				c.ProxyLabel = "Mạng gốc"
			case "block":
				c.ProxyLabel = "Ngắt mạng"
			default:
				if s.cfg.DefaultMode == "proxy" && s.cfg.DefaultNodeID != "" {
					c.ProxyLabel = "Mặc định (Proxy)"
				} else if s.cfg.DefaultMode == "block" {
					c.ProxyLabel = "Mặc định (Ngắt)"
				} else {
					c.ProxyLabel = "Mặc định (Trực tiếp)"
				}
			}
		} else {
			if c.Hostname == "" {
				c.Hostname = "Thiết bị " + c.MAC[len(c.MAC)-5:]
			}
			c.ProxyMode = "default"
			c.ProxyLabel = "Mặc định"
		}
		return c
	}

	localMAC := getLocalRouterMAC()
	masterName := "Bộ phát chính (Master)"
	if s.cfg.Mesh.Role == "master" && strings.TrimSpace(s.cfg.Mesh.NodeName) != "" {
		masterName = strings.TrimSpace(s.cfg.Mesh.NodeName) + " (Chính)"
	}

	// Track MACs of Mesh peers themselves + clients directly attached to ONLINE Mesh nodes
	meshUnitMACs := map[string]bool{localMAC: true}
	nodeOwnedClientMACs := map[string]bool{}

	rawPeers := getSortedMeshPeersLocked()
	peers = make([]MeshPeer, 0, len(rawPeers))
	for _, p := range rawPeers {
		pmac := normalizeMAC(p.MAC)
		meshUnitMACs[pmac] = true
		if p.Online {
			for _, c := range p.Clients {
				cmac := normalizeMAC(c.MAC)
				if cmac != "" && cmac != localMAC && cmac != pmac {
					nodeOwnedClientMACs[cmac] = true
				}
			}
		}
	}

	for _, p := range rawPeers {
		pmac := normalizeMAC(p.MAC)
		pName := p.Name
		if pName == "" {
			pName = "Cục Mesh " + p.IP
		}
		var enrichedNodeClients []MeshClientInfo
		if p.Online {
			seen := map[string]bool{}
			for _, c := range p.Clients {
				cmac := normalizeMAC(c.MAC)
				if cmac == "" || meshUnitMACs[cmac] || seen[cmac] {
					continue
				}
				seen[cmac] = true
				ec := enrich(c, pmac, pName, "node")
				enrichedNodeClients = append(enrichedNodeClients, ec)
				allClients = append(allClients, ec)
			}
		}
		p.Clients = enrichedNodeClients
		p.ClientCount = len(enrichedNodeClients)
		peers = append(peers, p)
	}

	// Local clients attached directly to Master (exclude Mesh peer routers & clients owned by online Nodes)
	localRaw := collectLocalMeshClients()
	seenMaster := map[string]bool{}
	for _, c := range localRaw {
		cmac := normalizeMAC(c.MAC)
		if cmac == "" || meshUnitMACs[cmac] || nodeOwnedClientMACs[cmac] || seenMaster[cmac] {
			continue
		}
		seenMaster[cmac] = true
		ec := enrich(c, localMAC, masterName, "master")
		masterClients = append(masterClients, ec)
		allClients = append(allClients, ec)
	}

	// Also include any online ARP/DHCP device not caught by iwpriv/brctl (e.g. wired client on Master switch)
	for _, ld := range liveDevs {
		if !ld.Online {
			continue
		}
		cmac := normalizeMAC(ld.MAC)
		if cmac == "" || meshUnitMACs[cmac] || nodeOwnedClientMACs[cmac] || seenMaster[cmac] {
			continue
		}
		seenMaster[cmac] = true
		ec := enrich(MeshClientInfo{MAC: cmac, Band: "Dây LAN", RSSI: 0}, localMAC, masterName, "master")
		masterClients = append(masterClients, ec)
		allClients = append(allClients, ec)
	}

	sort.Slice(masterClients, func(i, j int) bool { return masterClients[i].IP < masterClients[j].IP })
	sort.Slice(allClients, func(i, j int) bool {
		if allClients[i].NodeRole != allClients[j].NodeRole {
			return allClients[i].NodeRole == "master"
		}
		if allClients[i].NodeName != allClients[j].NodeName {
			return allClients[i].NodeName < allClients[j].NodeName
		}
		return allClients[i].IP < allClients[j].IP
	})
	return masterClients, peers, allClients
}

func getLocalRouterMAC() string {
	if iface, err := net.InterfaceByName("br0"); err == nil && len(iface.HardwareAddr) == 6 {
		return strings.ToUpper(iface.HardwareAddr.String())
	}
	m := runCmdOut("nvram", "get", "il0macaddr")
	if m != "" {
		return strings.ToUpper(m)
	}
	return "00:00:00:00:00:01"
}

func readLocalWiFiConfig(rssi int) MeshWiFiSync {
	return MeshWiFiSync{
		RTSSID:      runCmdOut("nvram", "get", "rt_ssid"),
		RTAuthMode:  runCmdOut("nvram", "get", "rt_auth_mode"),
		RTCrypto:    runCmdOut("nvram", "get", "rt_crypto"),
		RTPSK:       runCmdOut("nvram", "get", "rt_wpa_psk"),
		WLSSID:      runCmdOut("nvram", "get", "wl_ssid"),
		WLAuthMode:  runCmdOut("nvram", "get", "wl_auth_mode"),
		WLCrypto:    runCmdOut("nvram", "get", "wl_crypto"),
		WLPSK:       runCmdOut("nvram", "get", "wl_wpa_psk"),
		RoamingRSSI: rssi,
	}
}

func applyRoamingAssistant(rssi int) {
	if rssi >= -40 || rssi < -95 {
		rssi = -78
	}
	assoc := rssi + 5
	_ = runCmd("iwpriv", "ra0", "set", fmt.Sprintf("KickStaRssiLow=%d", rssi))
	_ = runCmd("iwpriv", "ra0", "set", fmt.Sprintf("AssocReqRssiThres=%d", assoc))
	_ = runCmd("iwpriv", "rai0", "set", fmt.Sprintf("KickStaRssiLow=%d", rssi))
	_ = runCmd("iwpriv", "rai0", "set", fmt.Sprintf("AssocReqRssiThres=%d", assoc))
}

func applyWiFiSyncOnNode(w MeshWiFiSync) bool {
	cur := readLocalWiFiConfig(w.RoamingRSSI)
	changed := false
	setIfDiff := func(key, curVal, newVal string) {
		if newVal != "" && curVal != newVal {
			_ = runCmd("nvram", "set", key+"="+newVal)
			changed = true
		}
	}
	setIfDiff("rt_ssid", cur.RTSSID, w.RTSSID)
	setIfDiff("rt_auth_mode", cur.RTAuthMode, w.RTAuthMode)
	setIfDiff("rt_crypto", cur.RTCrypto, w.RTCrypto)
	if w.RTAuthMode == "open" {
		if cur.RTPSK != "" {
			_ = runCmd("nvram", "set", "rt_wpa_psk=")
			changed = true
		}
	} else {
		setIfDiff("rt_wpa_psk", cur.RTPSK, w.RTPSK)
	}

	setIfDiff("wl_ssid", cur.WLSSID, w.WLSSID)
	setIfDiff("wl_auth_mode", cur.WLAuthMode, w.WLAuthMode)
	setIfDiff("wl_crypto", cur.WLCrypto, w.WLCrypto)
	if w.WLAuthMode == "open" {
		if cur.WLPSK != "" {
			_ = runCmd("nvram", "set", "wl_wpa_psk=")
			changed = true
		}
	} else {
		setIfDiff("wl_wpa_psk", cur.WLPSK, w.WLPSK)
	}

	applyRoamingAssistant(w.RoamingRSSI)
	if changed {
		_ = runCmd("nvram", "commit")
		_ = runCmd("restart_wireless")
		logApp("VK-Mesh Node: Đã đồng bộ Wi-Fi từ Máy chủ Mesh (2.4G: %s | 5G: %s)", w.RTSSID, w.WLSSID)
	}
	return changed
}

func applyMeshRoleToRouter(mc MeshConfig) {
	bhSSID, bhPSK := deriveBackhaulCreds(mc.MeshKey)

	switch mc.Role {
	case "master":
		// Ensure router operates in Gateway/Router mode
		_ = runCmd("nvram", "set", "sw_mode=1")
		_ = runCmd("nvram", "set", "wan_route_x=IP_Routed")
		// Enable hidden encrypted 5GHz backhaul AP for Wireless Mesh Nodes (main Wi-Fi untouched!)
		_ = runCmd("nvram", "set", "wl_guest_enable=1")
		_ = runCmd("nvram", "set", "wl_guest_closed=1")
		_ = runCmd("nvram", "set", "wl_guest_lan_isolate=0")
		_ = runCmd("nvram", "set", "wl_guest_ssid="+bhSSID)
		_ = runCmd("nvram", "set", "wl_guest_auth_mode=psk")
		_ = runCmd("nvram", "set", "wl_guest_wpa_mode=2")
		_ = runCmd("nvram", "set", "wl_guest_crypto=aes")
		_ = runCmd("nvram", "set", "wl_guest_wpa_psk="+bhPSK)
		_ = runCmd("nvram", "commit")
		applyRoamingAssistant(mc.RoamingRSSI)
		go func() {
			_ = runCmd("restart_wireless")
		}()
		logApp("VK-Mesh: Kích hoạt chế độ MÁY CHỦ MESH (ROM %s | Backhaul ẩn: %s)", MeshROMVersion, bhSSID)

	case "node":
		// Switch into AP / Bridge mode so all clients belong to Master LAN & Master VPN/Proxy!
		_ = runCmd("nvram", "set", "sw_mode=3")
		_ = runCmd("nvram", "set", "wan_route_x=IP_Bridged")
		_ = runCmd("nvram", "set", "dhcp_enable_x=0")
		_ = runCmd("nvram", "set", "lan_proto_x=1") // Get IP via DHCP from Master
		_ = runCmd("nvram", "set", "wl_guest_enable=0")
		if mc.Backhaul == "wireless" {
			// 5GHz AP + AP-Client LAN Bridge connecting to Master's encrypted hidden backhaul SSID
			_ = runCmd("nvram", "set", "wl_mode_x=4")
			_ = runCmd("nvram", "set", "wl_sta_wisp=0")
			_ = runCmd("nvram", "set", "wl_sta_auto=1")
			_ = runCmd("nvram", "set", "wl_sta_ssid="+bhSSID)
			_ = runCmd("nvram", "set", "wl_sta_auth_mode=psk")
			_ = runCmd("nvram", "set", "wl_sta_wpa_mode=2")
			_ = runCmd("nvram", "set", "wl_sta_crypto=aes")
			_ = runCmd("nvram", "set", "wl_sta_wpa_psk="+bhPSK)
		} else {
			// Wired Ethernet Backhaul (full 5GHz radio for clients!)
			_ = runCmd("nvram", "set", "wl_mode_x=0")
		}
		_ = runCmd("nvram", "commit")
		applyRoamingAssistant(mc.RoamingRSSI)
		logApp("VK-Mesh: Kích hoạt chế độ CỤC MESH (%s -> Master %s, ROM %s)", mc.Backhaul, mc.MasterIP, MeshROMVersion)

	default: // off
		_ = runCmd("nvram", "set", "wl_guest_enable=0")
		_ = runCmd("nvram", "set", "wl_mode_x=0")
		_ = runCmd("nvram", "commit")
		logApp("VK-Mesh: Đã tắt chế độ Mesh (chạy độc lập)")
	}
}

func startMeshServerAndLoops() {
	// Start Mesh authenticated control listener on :18443
	mux := http.NewServeMux()
	mux.HandleFunc("/mesh/heartbeat", handleMeshHeartbeat)
	mux.HandleFunc("/mesh/apply_wifi", handleMeshApplyWiFi)
	mux.HandleFunc("/mesh/reboot", handleMeshNodeReboot)

	go func() {
		addr := fmt.Sprintf("0.0.0.0:%d", MeshControlPort)
		if err := http.ListenAndServe(addr, mux); err != nil {
			logApp("VK-Mesh server lỗi: %v", err)
		}
	}()

	// Periodic loop: if Node -> send authenticated heartbeat to Master; if Master -> expire offline peers
	go func() {
		for {
			time.Sleep(12 * time.Second)
			appState.mu.Lock()
			mc := appState.cfg.Mesh
			appState.mu.Unlock()

			if mc.Role == "node" && mc.MasterIP != "" {
				sendNodeHeartbeat(mc)
			} else if mc.Role == "master" {
				now := time.Now().Unix()
				appState.mu.Lock()
				for _, p := range appState.meshPeers {
					p.Online = (now - p.LastUnix) < 45
				}
				appState.mu.Unlock()
			}
		}
	}()
}

func handleMeshHeartbeat(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32*1024))
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var pkt MeshPacket
	if err := json.Unmarshal(body, &pkt); err != nil {
		w.WriteHeader(400)
		return
	}

	appState.mu.Lock()
	mc := appState.cfg.Mesh
	appState.mu.Unlock()

	if mc.Role != "master" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "Router này không phải Máy chủ Mesh"})
		return
	}

	payload := fmt.Sprintf("%s|%s|%s|%d", pkt.ROMMagic, pkt.ROMVersion, pkt.MAC, pkt.Timestamp)
	if err := verifyMeshSig(mc.MeshKey, pkt.ROMMagic, pkt.ROMVersion, payload, pkt.Sig); err != nil {
		logApp("VK-Mesh CHẶN kết nối trái phép từ %s (%s): %v", r.RemoteAddr, pkt.ROMVersion, err)
		w.WriteHeader(403)
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}

	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	mac := normalizeMAC(pkt.MAC)
	appState.mu.Lock()
	if appState.meshPeers == nil {
		appState.meshPeers = map[string]*MeshPeer{}
	}
	appState.meshPeers[mac] = &MeshPeer{
		MAC:         mac,
		Name:        pkt.Name,
		IP:          ip,
		ROMVersion:  pkt.ROMVersion,
		Backhaul:    pkt.Backhaul,
		LastSeen:    time.Now().Format("15:04:05 02/01"),
		LastUnix:    time.Now().Unix(),
		Online:      true,
		ClientCount: len(pkt.Clients),
		Clients:     pkt.Clients,
	}
	appState.mu.Unlock()

	var wifiPtr *MeshWiFiSync
	if mc.SyncWiFi {
		wf := readLocalWiFiConfig(mc.RoamingRSSI)
		wifiPtr = &wf
	}
	writeJSON(w, map[string]interface{}{
		"ok":          true,
		"rom_magic":   MeshROMMagic,
		"rom_version": MeshROMVersion,
		"wifi":        wifiPtr,
	})
}

func sendNodeHeartbeat(mc MeshConfig) {
	mac := getLocalRouterMAC()
	ts := time.Now().Unix()
	payload := fmt.Sprintf("%s|%s|%s|%d", MeshROMMagic, MeshROMVersion, mac, ts)
	localClients := collectLocalMeshClients()
	pkt := MeshPacket{
		ROMMagic:   MeshROMMagic,
		ROMVersion: MeshROMVersion,
		MAC:        mac,
		Name:       mc.NodeName,
		Backhaul:   mc.Backhaul,
		Timestamp:  ts,
		Sig:        signMeshMsg(mc.MeshKey, payload),
		Clients:    localClients,
	}
	b, _ := json.Marshal(pkt)
	url := fmt.Sprintf("http://%s:%d/mesh/heartbeat", mc.MasterIP, MeshControlPort)
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		appState.mu.Lock()
		appState.meshLinked = false
		appState.meshLastErr = "Chưa kết nối được Máy chủ Mesh (" + mc.MasterIP + ")"
		appState.mu.Unlock()
		return
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	var res struct {
		OK         bool          `json:"ok"`
		Error      string        `json:"error"`
		ROMMagic   string        `json:"rom_magic"`
		ROMVersion string        `json:"rom_version"`
		WiFi       *MeshWiFiSync `json:"wifi"`
	}
	if err := json.Unmarshal(rb, &res); err != nil || !res.OK {
		appState.mu.Lock()
		appState.meshLinked = false
		if res.Error != "" {
			appState.meshLastErr = res.Error
		} else {
			appState.meshLastErr = "Không thể ghép nối với Bộ phát chính (sai mật khẩu hoặc thiết bị không tương thích)"
		}
		appState.mu.Unlock()
		return
	}
	if res.ROMMagic != MeshROMMagic || res.ROMVersion != MeshROMVersion {
		appState.mu.Lock()
		appState.meshLinked = false
		appState.meshLastErr = "Thiết bị không tương thích với hệ thống Mesh này"
		appState.mu.Unlock()
		return
	}

	appState.mu.Lock()
	appState.meshLinked = true
	appState.meshLastErr = ""
	appState.mu.Unlock()

	if mc.SyncWiFi && res.WiFi != nil {
		applyWiFiSyncOnNode(*res.WiFi)
	}
}

func handleMeshApplyWiFi(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32*1024))
	var pkt MeshPacket
	if err := json.Unmarshal(body, &pkt); err != nil || pkt.WiFi == nil {
		w.WriteHeader(400)
		return
	}
	appState.mu.Lock()
	mc := appState.cfg.Mesh
	appState.mu.Unlock()

	payload := fmt.Sprintf("SYNC|%s|%s|%d", pkt.ROMMagic, pkt.ROMVersion, pkt.Timestamp)
	if err := verifyMeshSig(mc.MeshKey, pkt.ROMMagic, pkt.ROMVersion, payload, pkt.Sig); err != nil {
		w.WriteHeader(403)
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	applyWiFiSyncOnNode(*pkt.WiFi)
	writeJSON(w, map[string]interface{}{"ok": true})
}

func handleMeshNodeReboot(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8*1024))
	var pkt MeshPacket
	if err := json.Unmarshal(body, &pkt); err != nil {
		w.WriteHeader(400)
		return
	}
	appState.mu.Lock()
	mc := appState.cfg.Mesh
	appState.mu.Unlock()

	payload := fmt.Sprintf("REBOOT|%s|%s|%d", pkt.ROMMagic, pkt.ROMVersion, pkt.Timestamp)
	if err := verifyMeshSig(mc.MeshKey, pkt.ROMMagic, pkt.ROMVersion, payload, pkt.Sig); err != nil {
		w.WriteHeader(403)
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
	go func() {
		time.Sleep(1 * time.Second)
		_ = runCmd("reboot")
	}()
}

func pushWiFiToMeshPeers(mc MeshConfig, peers []*MeshPeer) int {
	wf := readLocalWiFiConfig(mc.RoamingRSSI)
	ts := time.Now().Unix()
	payload := fmt.Sprintf("SYNC|%s|%s|%d", MeshROMMagic, MeshROMVersion, ts)
	pkt := MeshPacket{
		ROMMagic:   MeshROMMagic,
		ROMVersion: MeshROMVersion,
		Timestamp:  ts,
		Sig:        signMeshMsg(mc.MeshKey, payload),
		WiFi:       &wf,
	}
	b, _ := json.Marshal(pkt)
	client := &http.Client{Timeout: 5 * time.Second}
	okCnt := 0
	for _, p := range peers {
		if !p.Online || p.IP == "" {
			continue
		}
		resp, err := client.Post(fmt.Sprintf("http://%s:%d/mesh/apply_wifi", p.IP, MeshControlPort), "application/json", bytes.NewReader(b))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				okCnt++
			}
		}
	}
	return okCnt
}

func getSortedMeshPeersLocked() []MeshPeer {
	list := make([]MeshPeer, 0, len(appState.meshPeers))
	for _, p := range appState.meshPeers {
		list = append(list, *p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Online != list[j].Online {
			return list[i].Online
		}
		return list[i].IP < list[j].IP
	})
	return list
}

func meshHelperUnusedImportGuard() string {
	return strconv.Itoa(MeshControlPort)
}
