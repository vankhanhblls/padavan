package main

import (
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var appState *AppState

func logApp(format string, args ...interface{}) {
	_ = os.MkdirAll(RunDir, 0755)
	line := fmt.Sprintf("[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	f, err := os.OpenFile(AppLogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err == nil {
		_, _ = f.WriteString(line)
		_ = f.Close()
	}
	_ = exec.Command("logger", "-t", "VKProxy", fmt.Sprintf(format, args...)).Run()
}

func saveStorageAsync() {
	go func() {
		_ = exec.Command("/sbin/mtd_storage.sh", "save").Run()
	}()
}

type APIRequest struct {
	Action          string   `json:"action"`
	Text            string   `json:"text"`
	DefaultRawProto string   `json:"default_raw_proto"`
	NodeID          string     `json:"node_id"`
	NodeIDs         []string   `json:"node_ids"`
	Node            *ProxyNode `json:"node,omitempty"`
	URI             string     `json:"uri,omitempty"`
	ConfigData      *Config    `json:"config,omitempty"`
	SubID           string     `json:"sub_id"`
	SubName         string   `json:"sub_name"`
	SubURL          string   `json:"sub_url"`

	// Device settings
	MAC          string `json:"mac"`
	Name         string `json:"name"`
	LastIP       string `json:"last_ip"`
	Mode         string `json:"mode"`
	KillSwitch   bool   `json:"kill_switch"`
	BlockWebRTC  bool   `json:"block_webrtc"`
	Isolate      bool   `json:"isolate"`
	BlockAdminUI bool   `json:"block_admin_ui"`

	// Global settings
	Enabled           *bool  `json:"enabled"`
	GlobalAPIsolation *bool  `json:"global_ap_isolation"`
	GlobalBlockWebRTC *bool  `json:"global_block_webrtc"`
	DefaultMode       string `json:"default_mode"`
	DefaultNodeID     string `json:"default_node_id"`

	// 4G/5G Modem & SMS
	Port       string `json:"port"`
	SMSStorage string `json:"sms_storage"`
	SMSNumber  string `json:"sms_number"`
	SMSText    string `json:"sms_text"`
	SMSIndex   []int  `json:"sms_indices"`
	DeleteAll  bool   `json:"delete_all"`
	ATCmd      string `json:"at_cmd"`

	// VK-Mesh
	MeshRole        string `json:"mesh_role"`
	MeshKey         string `json:"mesh_key"`
	MeshNodeName    string `json:"mesh_node_name"`
	MeshBackhaul    string `json:"mesh_backhaul"`
	MeshMasterIP    string `json:"mesh_master_ip"`
	MeshRoamingRSSI int    `json:"mesh_roaming_rssi"`
	MeshSyncWiFi    *bool  `json:"mesh_sync_wifi"`
	PeerIP          string `json:"peer_ip"`
	PeerMAC         string `json:"peer_mac"`

	// OTA Firmware Update
	OTAMode             string `json:"ota_mode"`
	OTACheckInterval    int    `json:"ota_check_interval"`
	OTAAutoHour         *int   `json:"ota_auto_hour"`
	OTAUseProxyFallback *bool  `json:"ota_use_proxy_fallback"`
	OTAForce            bool   `json:"ota_force"`
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func handleAPI(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "Không đọc được yêu cầu"})
		return
	}
	var req APIRequest
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Dữ liệu JSON lỗi: " + err.Error()})
			return
		}
	}
	if req.Action == "" {
		req.Action = r.URL.Query().Get("action")
	}
	if req.Port == "" {
		req.Port = r.URL.Query().Get("port")
	}
	if req.Action == "" {
		req.Action = "state"
	}

	syncLocalTimezone()

	switch req.Action {
	case "state":
		appState.mu.Lock()
		devs := appState.discoverLiveDevicesLocked()
		running := xrayAPIReady()
		appState.xrayRunning = running
		resp := map[string]interface{}{
			"ok":               true,
			"xray_running":     running,
			"checking":         appState.checking,
			"check_prog":       appState.checkProg,
			"check_total":      appState.checkTotal,
			"config":           appState.cfg,
			"devices":          devs,
			"router_time":      time.Now().Format("02/01/2006 15:04:05"),
			"time_sync_source": appState.lastTimeSyncSource,
		}
		appState.mu.Unlock()
		writeJSON(w, resp)

	case "import_nodes":
		nodes, errs := ParseBulkText(req.Text, req.DefaultRawProto, "")
		if len(nodes) == 0 {
			msg := "Không tìm thấy proxy/VPN hợp lệ nào"
			if len(errs) > 0 {
				msg += " (" + strings.Join(errs[:minInt(len(errs), 3)], "; ") + ")"
			}
			writeJSON(w, map[string]interface{}{"ok": false, "error": msg})
			return
		}
		appState.mu.Lock()
		added, updated := mergeNodesLocked(&appState.cfg, nodes)
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		logApp("Nhập hàng loạt: +%d mới, %d cập nhật", added, updated)
		writeJSON(w, map[string]interface{}{
			"ok":      true,
			"added":   added,
			"updated": updated,
			"errors":  errs,
		})

	case "delete_node":
		appState.mu.Lock()
		if appState.isNodeUsedLocked(req.NodeID) {
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Node này đang được gán cho thiết bị! Hãy chuyển thiết bị sang node khác trước khi xóa để tránh gián đoạn."})
			return
		}
		var kept []ProxyNode
		for _, n := range appState.cfg.Nodes {
			if n.ID != req.NodeID {
				kept = append(kept, n)
			}
		}
		appState.cfg.Nodes = kept
		appState.apiRemoveOutboundLocked("node_" + req.NodeID)
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true})

	case "edit_node":
		targetID := strings.TrimSpace(req.NodeID)
		if targetID == "" && req.Node != nil {
			targetID = strings.TrimSpace(req.Node.ID)
		}
		if targetID == "" {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Thiếu ID máy chủ cần sửa"})
			return
		}

		appState.mu.Lock()
		idx := -1
		for i := range appState.cfg.Nodes {
			if appState.cfg.Nodes[i].ID == targetID {
				idx = i
				break
			}
		}
		if idx < 0 {
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Không tìm thấy máy chủ VPN/Proxy cần sửa"})
			return
		}

		existing := appState.cfg.Nodes[idx]
		var updated ProxyNode
		if strings.TrimSpace(req.URI) != "" {
			parsed, err := parseSingleLine(strings.TrimSpace(req.URI), existing.Protocol, existing.SubID)
			if err != nil {
				appState.mu.Unlock()
				writeJSON(w, map[string]interface{}{"ok": false, "error": "Đường dẫn URI không hợp lệ: " + err.Error()})
				return
			}
			updated = parsed
			if req.Node != nil && strings.TrimSpace(req.Node.Name) != "" {
				updated.Name = strings.TrimSpace(req.Node.Name)
			}
		} else if req.Node != nil {
			updated = *req.Node
			updated.Protocol = strings.ToLower(strings.TrimSpace(updated.Protocol))
			updated.Host = strings.TrimSpace(updated.Host)
			updated.Name = strings.TrimSpace(updated.Name)
			if updated.Protocol == "" {
				updated.Protocol = existing.Protocol
			}
			if updated.Host == "" || updated.Port <= 0 || updated.Port > 65535 {
				appState.mu.Unlock()
				writeJSON(w, map[string]interface{}{"ok": false, "error": "Địa chỉ máy chủ hoặc cổng không hợp lệ (1..65535)"})
				return
			}
			if updated.Name == "" {
				updated.Name = fmt.Sprintf("%s %s:%d", strings.ToUpper(updated.Protocol), updated.Host, updated.Port)
			}
		} else {
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Thiếu dữ liệu cập nhật máy chủ"})
			return
		}

		// Preserve original ID & SubID so bound devices remain attached seamlessly
		updated.ID = existing.ID
		updated.SubID = existing.SubID
		updated.RawURI = BuildNodeURI(updated)
		updated.Status = "untested"
		updated.LatencyMs = 0
		updated.ExitIP = ""
		updated.Country = ""
		updated.ISP = ""
		updated.CheckErr = ""
		updated.CheckedAt = ""

		appState.cfg.Nodes[idx] = updated
		if err := appState.HotReloadNodeLocked(updated); err != nil {
			appState.cfg.Nodes[idx] = existing
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Cập nhật Xray lỗi: " + err.Error()})
			return
		}
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		logApp("Đã sửa máy chủ VPN/Proxy [%s] (%s %s:%d)", updated.Name, updated.Protocol, updated.Host, updated.Port)
		writeJSON(w, map[string]interface{}{"ok": true, "node": updated})

	case "export_nodes":
		appState.mu.Lock()
		var lines []string
		for _, n := range appState.cfg.Nodes {
			u := BuildNodeURI(n)
			if u != "" {
				lines = append(lines, u)
			}
		}
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{
			"ok":    true,
			"count": len(lines),
			"text":  strings.Join(lines, "\n"),
		})

	case "export_config":
		appState.mu.Lock()
		cfgCopy := appState.cfg
		// Ensure every node has a fresh canonical RawURI in exported config
		nodesCopy := make([]ProxyNode, len(cfgCopy.Nodes))
		for i, n := range cfgCopy.Nodes {
			n.RawURI = BuildNodeURI(n)
			nodesCopy[i] = n
		}
		cfgCopy.Nodes = nodesCopy
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{
			"ok":          true,
			"version":     MeshROMVersion,
			"exported_at": time.Now().Format("2006-01-02 15:04:05"),
			"config":      cfgCopy,
		})

	case "import_config":
		if req.ConfigData == nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "File cấu hình không hợp lệ (thiếu đối tượng config)"})
			return
		}
		newCfg := *req.ConfigData
		if newCfg.Nodes == nil {
			newCfg.Nodes = []ProxyNode{}
		}
		if newCfg.Subscriptions == nil {
			newCfg.Subscriptions = []Subscription{}
		}
		if newCfg.Devices == nil {
			newCfg.Devices = []DeviceRule{}
		}
		if newCfg.DefaultMode != "direct" && newCfg.DefaultMode != "proxy" && newCfg.DefaultMode != "block" {
			newCfg.DefaultMode = "direct"
		}
		for i := range newCfg.Nodes {
			if newCfg.Nodes[i].ID == "" {
				newCfg.Nodes[i].ID = makeNodeID(newCfg.Nodes[i].Protocol, newCfg.Nodes[i].Host, newCfg.Nodes[i].Port, newCfg.Nodes[i].UUID+newCfg.Nodes[i].Password, newCfg.Nodes[i].Path)
			}
			if newCfg.Nodes[i].RawURI == "" {
				newCfg.Nodes[i].RawURI = BuildNodeURI(newCfg.Nodes[i])
			}
		}
		for i := range newCfg.Devices {
			newCfg.Devices[i].MAC = normalizeMAC(newCfg.Devices[i].MAC)
			if newCfg.Devices[i].Mode == "" {
				newCfg.Devices[i].Mode = "default"
			}
		}
		if newCfg.Mesh.Role == "" {
			newCfg.Mesh = defaultConfig().Mesh
		}

		appState.mu.Lock()
		if newCfg.OTA.Mode != "auto" && newCfg.OTA.Mode != "manual" {
			newCfg.OTA = appState.cfg.OTA
		}
		appState.cfg = newCfg
		for i := range appState.cfg.Devices {
			if appState.cfg.Devices[i].Mode == "proxy" && appState.cfg.Devices[i].Slot <= 0 {
				appState.cfg.Devices[i].Slot = appState.allocateSlotLocked(appState.cfg.Devices[i].MAC)
			}
		}
		_ = saveConfig(appState.cfg)
		if appState.cfg.Enabled && appState.cfg.Mesh.Role != "node" {
			appState.dnsMgr.SyncFromConfig(appState.cfg)
			_ = appState.startXrayLocked()
		} else {
			clearAllVKFirewall()
			appState.activeFWTag = ""
			appState.lastAPIsoVal = "0"
			appState.dnsMgr.StopAll()
			_ = exec.Command("killall", "xray").Run()
			appState.xrayRunning = false
		}
		_ = appState.applyFirewallLocked()
		appState.mu.Unlock()
		saveStorageAsync()
		logApp("Đã khôi phục cấu hình VKProxy (%d máy chủ, %d thiết bị)", len(newCfg.Nodes), len(newCfg.Devices))
		writeJSON(w, map[string]interface{}{
			"ok":      true,
			"nodes":   len(newCfg.Nodes),
			"devices": len(newCfg.Devices),
		})

	case "clear_dead_nodes":
		appState.mu.Lock()
		var kept []ProxyNode
		removed := 0
		for _, n := range appState.cfg.Nodes {
			if n.Status == "fail" && !appState.isNodeUsedLocked(n.ID) {
				appState.apiRemoveOutboundLocked("node_" + n.ID)
				removed++
				continue
			}
			kept = append(kept, n)
		}
		appState.cfg.Nodes = kept
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true, "removed": removed})

	case "add_sub":
		subURL := strings.TrimSpace(req.SubURL)
		if !strings.HasPrefix(strings.ToLower(subURL), "http://") && !strings.HasPrefix(strings.ToLower(subURL), "https://") {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "LinkSub phải bắt đầu bằng http:// hoặc https://"})
			return
		}
		h := md5.Sum([]byte(subURL))
		subID := "sub_" + hex.EncodeToString(h[:])[:8]
		name := strings.TrimSpace(req.SubName)
		if name == "" {
			name = "LinkSub " + subID[4:]
		}
		count, err := fetchAndImportSub(subID, name, subURL)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "count": count, "sub_id": subID})

	case "update_sub":
		appState.mu.Lock()
		var target Subscription
		found := false
		for _, sb := range appState.cfg.Subscriptions {
			if sb.ID == req.SubID {
				target = sb
				found = true
				break
			}
		}
		appState.mu.Unlock()
		if !found {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Không tìm thấy LinkSub"})
			return
		}
		count, err := fetchAndImportSub(target.ID, target.Name, target.URL)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "count": count})

	case "delete_sub":
		appState.mu.Lock()
		var keptSubs []Subscription
		for _, sb := range appState.cfg.Subscriptions {
			if sb.ID != req.SubID {
				keptSubs = append(keptSubs, sb)
			}
		}
		appState.cfg.Subscriptions = keptSubs
		var keptNodes []ProxyNode
		for _, n := range appState.cfg.Nodes {
			if n.SubID == req.SubID && !appState.isNodeUsedLocked(n.ID) {
				appState.apiRemoveOutboundLocked("node_" + n.ID)
				continue
			}
			keptNodes = append(keptNodes, n)
		}
		appState.cfg.Nodes = keptNodes
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true})

	case "check_node":
		appState.mu.Lock()
		node, ok := appState.findNodeLocked(req.NodeID)
		appState.mu.Unlock()
		if !ok {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Không tìm thấy node"})
			return
		}
		res := appState.CheckNode(node)
		appState.mu.Lock()
		for i := range appState.cfg.Nodes {
			if appState.cfg.Nodes[i].ID == res.ID {
				appState.cfg.Nodes[i] = res
				break
			}
		}
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{"ok": true, "node": res})

	case "check_all":
		appState.mu.Lock()
		if appState.checking {
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": true, "message": "Đang kiểm tra hàng loạt..."})
			return
		}
		nodesCopy := make([]ProxyNode, len(appState.cfg.Nodes))
		copy(nodesCopy, appState.cfg.Nodes)
		appState.checking = true
		appState.checkProg = 0
		appState.checkTotal = len(nodesCopy)
		appState.mu.Unlock()

		go func(list []ProxyNode) {
			defer func() {
				appState.mu.Lock()
				appState.checking = false
				_ = saveConfig(appState.cfg)
				appState.mu.Unlock()
			}()
			sem := make(chan struct{}, 4) // 4 concurrent checks safe for MT7621A
			var wg sync.WaitGroup
			for _, n := range list {
				wg.Add(1)
				sem <- struct{}{}
				go func(target ProxyNode) {
					defer wg.Done()
					defer func() { <-sem }()
					res := appState.CheckNode(target)
					appState.mu.Lock()
					for i := range appState.cfg.Nodes {
						if appState.cfg.Nodes[i].ID == res.ID {
							appState.cfg.Nodes[i] = res
							break
						}
					}
					appState.checkProg++
					appState.mu.Unlock()
				}(n)
			}
			wg.Wait()
		}(nodesCopy)

		writeJSON(w, map[string]interface{}{"ok": true, "total": len(nodesCopy)})

	case "set_device":
		mac := normalizeMAC(req.MAC)
		if len(mac) != 17 {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Địa chỉ MAC không hợp lệ"})
			return
		}
		mode := req.Mode
		if mode != "default" && mode != "direct" && mode != "proxy" && mode != "block" {
			mode = "default"
		}
		appState.mu.Lock()
		if mode == "proxy" {
			if _, ok := appState.findNodeLocked(req.NodeID); !ok {
				appState.mu.Unlock()
				writeJSON(w, map[string]interface{}{"ok": false, "error": "Vui lòng chọn một Proxy/VPN hợp lệ trước khi áp dụng"})
				return
			}
		}

		slot := appState.allocateSlotLocked(mac)
		newRule := DeviceRule{
			MAC:          mac,
			Name:         strings.TrimSpace(req.Name),
			LastIP:       strings.TrimSpace(req.LastIP),
			Slot:         slot,
			Mode:         mode,
			NodeID:       req.NodeID,
			KillSwitch:   req.KillSwitch,
			BlockWebRTC:  req.BlockWebRTC,
			Isolate:      req.Isolate,
			BlockAdminUI: req.BlockAdminUI,
		}
		// Enforce Kill-Switch automatically when switching to proxy unless explicitly off
		var oldCopy *DeviceRule
		idx := -1
		for i := range appState.cfg.Devices {
			if normalizeMAC(appState.cfg.Devices[i].MAC) == mac {
				tmp := appState.cfg.Devices[i]
				oldCopy = &tmp
				idx = i
				break
			}
		}
		if idx >= 0 {
			appState.cfg.Devices[idx] = newRule
		} else {
			appState.cfg.Devices = append(appState.cfg.Devices, newRule)
		}

		// Zero-downtime, zero-leak hot-swap for ONLY this device!
		err := appState.HotSwitchDeviceLocked(newRule, oldCopy)
		if err != nil {
			// Rollback config if hot-swap failed
			if oldCopy != nil && idx >= 0 {
				appState.cfg.Devices[idx] = *oldCopy
			}
			appState.mu.Unlock()
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true, "device": newRule})

	case "set_global":
		appState.mu.Lock()
		oldDefMode := appState.cfg.DefaultMode
		oldDefNode := appState.cfg.DefaultNodeID
		if req.Enabled != nil {
			appState.cfg.Enabled = *req.Enabled
		}
		if req.GlobalAPIsolation != nil {
			appState.cfg.GlobalAPIsolation = *req.GlobalAPIsolation
		}
		if req.GlobalBlockWebRTC != nil {
			appState.cfg.GlobalBlockWebRTC = *req.GlobalBlockWebRTC
		}
		if req.DefaultMode == "direct" || req.DefaultMode == "proxy" || req.DefaultMode == "block" {
			appState.cfg.DefaultMode = req.DefaultMode
		}
		appState.cfg.DefaultNodeID = req.DefaultNodeID

		if appState.cfg.Enabled {
			if err := appState.ensureXrayRunningLocked(); err != nil {
				appState.mu.Unlock()
				writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
				return
			}
			// Hot-update default routing rules without restarting Xray or touching per-device rules!
			if appState.cfg.DefaultMode == "proxy" && appState.cfg.DefaultNodeID != "" {
				if node, ok := appState.findNodeLocked(appState.cfg.DefaultNodeID); ok {
					_ = appState.apiEnsureOutboundLocked(node)
					if appState.dnsMgr != nil {
						_ = appState.dnsMgr.EnsureSlot(0)
					}
					_ = appState.apiSetRuleLocked("rule_default", []string{"in_default", "socks_default", "udp_default"}, "node_"+node.ID)
					if oldDefMode == "proxy" && oldDefNode != appState.cfg.DefaultNodeID {
						appState.apiBounceDefaultInboundLocked()
					}
				}
			} else {
				_ = appState.apiSetRuleLocked("rule_default", []string{"in_default", "socks_default", "udp_default"}, "block")
				if appState.dnsMgr != nil {
					appState.dnsMgr.StopSlot(0)
				}
			}
			_ = appState.applyFirewallLocked()
			if oldDefNode != "" && oldDefNode != appState.cfg.DefaultNodeID && !appState.isNodeUsedLocked(oldDefNode) {
				appState.apiRemoveOutboundLocked("node_" + oldDefNode)
			}
		} else {
			clearAllVKFirewall()
			appState.activeFWTag = ""
			appState.lastAPIsoVal = "0"
			if appState.dnsMgr != nil {
				appState.dnsMgr.StopAll()
			}
			_ = exec.Command("killall", "xray").Run()
			appState.xrayRunning = false
		}
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true})

	case "logs":
		writeJSON(w, map[string]interface{}{
			"ok":       true,
			"app_log":  readTailFile(AppLogFile, 100),
			"xray_log": readTailFile(XrayLogFile, 100),
		})

	case "sync_time":
		src, ts, ok := SyncTimeSmart()
		if ok {
			appState.mu.Lock()
			appState.lastTimeSyncSource = src
			appState.mu.Unlock()
		}
		writeJSON(w, map[string]interface{}{
			"ok":          ok,
			"source":      src,
			"router_time": ts,
			"error":       func() string { if ok { return "" }; return "Chưa nhận được tín hiệu giờ từ mạng hoặc sóng SIM 4G/5G" }(),
		})

	case "modem_status":
		st := getModemStatus(req.Port)
		writeJSON(w, map[string]interface{}{
			"ok":          true,
			"modem":       st,
			"router_time": time.Now().Format("02/01/2006 15:04:05"),
		})

	case "sms_list":
		msgs, port, err := listSMS(req.Port)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "port": port})
			return
		}
		if msgs == nil {
			msgs = []SMSMessage{}
		}
		writeJSON(w, map[string]interface{}{"ok": true, "port": port, "messages": msgs})

	case "sms_send":
		if err := sendSMS(req.Port, req.SMSNumber, req.SMSText); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true})

	case "sms_delete":
		if err := deleteSMS(req.Port, req.SMSStorage, req.SMSIndex, req.DeleteAll); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true})

	case "fix_usb":
		report, err := fixUSBModem()
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "report": report})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "report": report})

	case "fix_sms":
		report, port, err := fixSMS(req.Port)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "report": report, "port": port})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "report": report, "port": port})

	case "at_cmd":
		out, port, err := runCustomAT(req.Port, req.ATCmd)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "port": port})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "port": port, "output": out})

	case "traffic":
		ifaces, ts := readNetworkTraffic()
		writeJSON(w, map[string]interface{}{
			"ok":           true,
			"timestamp_ms": ts,
			"interfaces":   ifaces,
		})

	case "mesh_state":
		lanIP, _, _ := getRouterLANInfo()
		appState.mu.Lock()
		mc := appState.cfg.Mesh
		masterClients, peers, allClients := appState.buildMeshTopologyLocked()
		linked := appState.meshLinked
		lastErr := appState.meshLastErr
		appState.mu.Unlock()
		bhSSID, _ := deriveBackhaulCreds(mc.MeshKey)
		masterName := "Bộ phát chính (Master)"
		if mc.Role == "master" && strings.TrimSpace(mc.NodeName) != "" {
			masterName = strings.TrimSpace(mc.NodeName) + " (Chính)"
		}
		writeJSON(w, map[string]interface{}{
			"ok":             true,
			"rom_version":    MeshROMVersion,
			"local_mac":      getLocalRouterMAC(),
			"local_ip":       lanIP,
			"master_name":    masterName,
			"backhaul_ssid":  bhSSID,
			"mesh":           mc,
			"peers":          peers,
			"master_clients": masterClients,
			"all_clients":    allClients,
			"linked":         linked,
			"last_error":     lastErr,
			"router_time":    time.Now().Format("02/01/2006 15:04:05"),
		})

	case "mesh_save":
		role := req.MeshRole
		if role != "off" && role != "master" && role != "node" {
			role = "off"
		}
		key := strings.TrimSpace(req.MeshKey)
		if len(key) < 4 {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Mã ghép nối Mesh Key tối thiểu 4 ký tự"})
			return
		}
		bh := req.MeshBackhaul
		if bh != "wireless" {
			bh = "wired"
		}
		rssi := req.MeshRoamingRSSI
		if rssi >= -40 || rssi < -95 {
			rssi = -78
		}
		appState.mu.Lock()
		appState.cfg.Mesh.Role = role
		appState.cfg.Mesh.MeshKey = key
		if strings.TrimSpace(req.MeshNodeName) != "" {
			appState.cfg.Mesh.NodeName = strings.TrimSpace(req.MeshNodeName)
		}
		appState.cfg.Mesh.Backhaul = bh
		if strings.TrimSpace(req.MeshMasterIP) != "" {
			appState.cfg.Mesh.MasterIP = strings.TrimSpace(req.MeshMasterIP)
		}
		appState.cfg.Mesh.RoamingRSSI = rssi
		if req.MeshSyncWiFi != nil {
			appState.cfg.Mesh.SyncWiFi = *req.MeshSyncWiFi
		}
		mc := appState.cfg.Mesh
		_ = saveConfig(appState.cfg)
		_ = appState.applyFirewallLocked()
		appState.mu.Unlock()
		applyMeshRoleToRouter(mc)
		saveStorageAsync()
		writeJSON(w, map[string]interface{}{"ok": true, "mesh": mc})

	case "mesh_sync_all":
		appState.mu.Lock()
		mc := appState.cfg.Mesh
		var peers []*MeshPeer
		for _, p := range appState.meshPeers {
			cp := *p
			peers = append(peers, &cp)
		}
		appState.mu.Unlock()
		if mc.Role != "master" {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Chỉ Máy chủ Mesh mới đồng bộ được xuống các cục Mesh"})
			return
		}
		cnt := pushWiFiToMeshPeers(mc, peers)
		writeJSON(w, map[string]interface{}{"ok": true, "synced": cnt})

	case "mesh_remove_node":
		mac := normalizeMAC(req.PeerMAC)
		appState.mu.Lock()
		delete(appState.meshPeers, mac)
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{"ok": true})

	case "mesh_reboot_node":
		appState.mu.Lock()
		mc := appState.cfg.Mesh
		appState.mu.Unlock()
		if req.PeerIP == "" {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Thiếu IP cục Mesh"})
			return
		}
		ts := time.Now().Unix()
		payload := fmt.Sprintf("REBOOT|%s|%s|%d", MeshROMMagic, MeshROMVersion, ts)
		pkt := MeshPacket{
			ROMMagic:   MeshROMMagic,
			ROMVersion: MeshROMVersion,
			Timestamp:  ts,
			Sig:        signMeshMsg(mc.MeshKey, payload),
		}
		b, _ := json.Marshal(pkt)
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Post(fmt.Sprintf("http://%s:%d/mesh/reboot", req.PeerIP, MeshControlPort), "application/json", strings.NewReader(string(b)))
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "Không gửi được lệnh khởi động lại tới " + req.PeerIP})
			return
		}
		_ = resp.Body.Close()
		writeJSON(w, map[string]interface{}{"ok": true})

	case "ota_status":
		appState.mu.Lock()
		otaCfg := appState.cfg.OTA
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{
			"ok":     true,
			"config": otaCfg,
			"status": otaMgr.GetStatus(),
		})

	case "ota_check":
		st := otaMgr.CheckForUpdate()
		appState.mu.Lock()
		otaCfg := appState.cfg.OTA
		appState.mu.Unlock()
		writeJSON(w, map[string]interface{}{
			"ok":     st.State != "error",
			"error":  st.Error,
			"config": otaCfg,
			"status": st,
		})

	case "ota_save":
		appState.mu.Lock()
		if req.OTAMode == "auto" || req.OTAMode == "manual" {
			appState.cfg.OTA.Mode = req.OTAMode
		}
		if req.OTACheckInterval >= 1 && req.OTACheckInterval <= 168 {
			appState.cfg.OTA.CheckInterval = req.OTACheckInterval
		}
		if req.OTAAutoHour != nil && *req.OTAAutoHour >= -1 && *req.OTAAutoHour <= 23 {
			appState.cfg.OTA.AutoHour = *req.OTAAutoHour
		}
		if req.OTAUseProxyFallback != nil {
			appState.cfg.OTA.UseProxyFallback = *req.OTAUseProxyFallback
		}
		otaCfg := appState.cfg.OTA
		_ = saveConfig(appState.cfg)
		appState.mu.Unlock()
		saveStorageAsync()
		logApp("Lưu cấu hình cập nhật Online: mode=%s, interval=%dh, hour=%d, proxy_fallback=%v",
			otaCfg.Mode, otaCfg.CheckInterval, otaCfg.AutoHour, otaCfg.UseProxyFallback)
		writeJSON(w, map[string]interface{}{"ok": true, "config": otaCfg})

	case "ota_upgrade":
		if err := otaMgr.StartUpgrade(req.OTAForce); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "status": otaMgr.GetStatus()})

	default:
		writeJSON(w, map[string]interface{}{"ok": false, "error": "Action không hợp lệ: " + req.Action})
	}
}

func mergeNodesLocked(cfg *Config, incoming []ProxyNode) (int, int) {
	byID := map[string]int{}
	for i, n := range cfg.Nodes {
		byID[n.ID] = i
	}
	added, updated := 0, 0
	for _, n := range incoming {
		if idx, exists := byID[n.ID]; exists {
			// Preserve check status
			n.Status = cfg.Nodes[idx].Status
			n.LatencyMs = cfg.Nodes[idx].LatencyMs
			n.ExitIP = cfg.Nodes[idx].ExitIP
			n.Country = cfg.Nodes[idx].Country
			n.ISP = cfg.Nodes[idx].ISP
			n.CheckedAt = cfg.Nodes[idx].CheckedAt
			cfg.Nodes[idx] = n
			updated++
		} else {
			cfg.Nodes = append(cfg.Nodes, n)
			byID[n.ID] = len(cfg.Nodes) - 1
			added++
		}
	}
	return added, updated
}

func fetchAndImportSub(subID, name, subURL string) (int, error) {
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	req, err := http.NewRequest("GET", subURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "v2rayN/6.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("không tải được LinkSub: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("LinkSub trả về HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return 0, err
	}

	nodes, _ := ParseBulkText(string(raw), "socks5", subID)
	if len(nodes) == 0 {
		return 0, fmt.Errorf("LinkSub không chứa node VMess/VLESS/Trojan/SS/Proxy hợp lệ")
	}

	appState.mu.Lock()
	// Remove stale nodes from this subscription that are NOT currently bound to any device
	newIDSet := map[string]bool{}
	for _, n := range nodes {
		newIDSet[n.ID] = true
	}
	var kept []ProxyNode
	for _, existing := range appState.cfg.Nodes {
		if existing.SubID == subID && !newIDSet[existing.ID] && !appState.isNodeUsedLocked(existing.ID) {
			appState.apiRemoveOutboundLocked("node_" + existing.ID)
			continue
		}
		kept = append(kept, existing)
	}
	appState.cfg.Nodes = kept
	mergeNodesLocked(&appState.cfg, nodes)

	sub := Subscription{
		ID:        subID,
		Name:      name,
		URL:       subURL,
		UpdatedAt: time.Now().Format("02/01/2006 15:04"),
		NodeCount: len(nodes),
	}
	found := false
	for i := range appState.cfg.Subscriptions {
		if appState.cfg.Subscriptions[i].ID == subID {
			appState.cfg.Subscriptions[i] = sub
			found = true
			break
		}
	}
	if !found {
		appState.cfg.Subscriptions = append(appState.cfg.Subscriptions, sub)
	}
	_ = saveConfig(appState.cfg)
	appState.mu.Unlock()
	saveStorageAsync()
	logApp("Cập nhật LinkSub [%s]: %d nodes", name, len(nodes))
	return len(nodes), nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func main() {
	syncLocalTimezone()
	rand.Seed(time.Now().UnixNano())
	cmd := "daemon"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	appState = &AppState{
		cfg:         loadConfig(),
		activeOut:   map[string]bool{},
		activeIn:    map[string]bool{},
		activeRules: map[string]bool{},
		dnsMgr:      newDNSProxyManager(),
		meshPeers:   map[string]*MeshPeer{},
	}

	switch cmd {
	case "stop":
		clearAllVKFirewall()
		_ = exec.Command("killall", "xray").Run()
		_ = exec.Command("killall", "vkproxy-ctl").Run()
		return

	case "sync-time":
		// Ask running daemon first (shares modemMu lock cleanly!), otherwise sync directly standalone
		resp, err := (&http.Client{Timeout: 15 * time.Second}).Get("http://" + HTTPListen + "/api?action=sync_time")
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		_, _, ok := SyncTimeSmart()
		if !ok {
			os.Exit(1)
		}
		return

	case "apply-fw":
		// Called by Padavan post_iptables_script.sh whenever WAN/firewall reloads!
		// Ask running daemon first, or apply directly if daemon isn't up yet.
		resp, err := (&http.Client{Timeout: 4 * time.Second}).Post("http://"+HTTPListen+"/apply-fw", "application/json", nil)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		appState.mu.Lock()
		_ = appState.applyFirewallLocked()
		appState.mu.Unlock()
		return

	case "daemon":
		// Lower daemon priority slightly so kernel Wi-Fi softirqs/tasklets always preempt userspace
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 5)
		_ = os.MkdirAll(RunDir, 0755)
		_ = os.MkdirAll(StorageDir, 0755)
		tuneSystemForProxy()

		appState.mu.Lock()
		if appState.cfg.Enabled && appState.cfg.Mesh.Role != "node" {
			appState.dnsMgr.SyncFromConfig(appState.cfg)
			if err := appState.startXrayLocked(); err != nil {
				logApp("Cảnh báo khi khởi động Xray: %v", err)
			}
		}
		_ = appState.applyFirewallLocked()
		if appState.cfg.Mesh.Role == "master" || appState.cfg.Mesh.Role == "node" {
			applyRoamingAssistant(appState.cfg.Mesh.RoamingRSSI)
		}
		appState.mu.Unlock()
		startMeshServerAndLoops()
		startAutoTimeSyncLoop()
		startAutoOTALoop()

		// Background Xray health watchdog (check readiness OUTSIDE mutex to avoid blocking API/UI)
		go func() {
			for {
				time.Sleep(15 * time.Second)
				appState.mu.Lock()
				needCheck := appState.cfg.Enabled && appState.cfg.Mesh.Role != "node"
				appState.mu.Unlock()
				if !needCheck {
					continue
				}
				if !xrayAPIReady() {
					appState.mu.Lock()
					if appState.cfg.Enabled && appState.cfg.Mesh.Role != "node" && !xrayAPIReady() {
						logApp("Phát hiện Xray ngừng hoạt động, đang tự khởi động lại...")
						_ = appState.startXrayLocked()
					}
					appState.mu.Unlock()
				}
			}
		}()

		mux := http.NewServeMux()
		mux.HandleFunc("/api", handleAPI)
		mux.HandleFunc("/apply-fw", func(w http.ResponseWriter, r *http.Request) {
			appState.mu.Lock()
			err := appState.applyFirewallLocked()
			appState.mu.Unlock()
			if err != nil {
				writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
				return
			}
			writeJSON(w, map[string]interface{}{"ok": true})
		})

		logApp("VKProxy Daemon đang lắng nghe tại %s", HTTPListen)
		if err := http.ListenAndServe(HTTPListen, mux); err != nil {
			logApp("HTTP server dừng: %v", err)
			os.Exit(1)
		}
	}
}
