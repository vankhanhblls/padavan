package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	StorageDir    = "/etc/storage/vkproxy"
	ConfigPath    = "/etc/storage/vkproxy/config.json"
	RunDir        = "/tmp/vkproxy"
	XrayBin       = "/usr/bin/xray"
	XrayConfig    = "/tmp/vkproxy/xray.json"
	XrayLogFile   = "/tmp/vkproxy/xray.log"
	AppLogFile    = "/tmp/vkproxy/vkproxy.log"
	XrayAPIServer = "127.0.0.1:10085"
	HTTPListen    = "127.0.0.1:18080"
	BaseRedirPort     = 13000
	BaseDNSPort       = 14000
	BaseSocksPort     = 15000
	BaseUDPTProxyPort = 16000
	DefaultRedir      = 12345
	DefaultUDPTProxy  = 12346
	DefaultDNS        = 12353
	DefaultSocks      = 12355
	MeshROMMagic    = "VANKHANH_PADAVAN_MIR3P_MESH"
	MeshROMVersion  = "VK-R3P-2026.1"
	MeshControlPort = 18443
)

type ProxyNode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"` // vmess, vless, trojan, ss, socks5, socks4, http, https
	RawURI      string `json:"raw_uri"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	AlterID     int    `json:"alter_id,omitempty"`
	Security    string `json:"security,omitempty"`
	Method      string `json:"method,omitempty"`
	Network     string `json:"network,omitempty"` // tcp, ws, grpc, httpupgrade, h2
	TLS         string `json:"tls,omitempty"`     // none, tls, reality
	SNI         string `json:"sni,omitempty"`
	HostHeader  string `json:"host_header,omitempty"`
	Path        string `json:"path,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	PublicKey   string `json:"public_key,omitempty"`
	ShortID     string `json:"short_id,omitempty"`
	Flow        string `json:"flow,omitempty"`
	ALPN        string `json:"alpn,omitempty"`
	SubID       string `json:"sub_id,omitempty"`

	// Runtime check status
	Status    string `json:"status"` // untested, ok, fail
	LatencyMs int    `json:"latency_ms"`
	ExitIP    string `json:"exit_ip"`
	Country   string `json:"country"`
	ISP       string `json:"isp"`
	CheckErr  string `json:"check_err,omitempty"`
	CheckedAt string `json:"checked_at,omitempty"`
}

type Subscription struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	UpdatedAt string `json:"updated_at"`
	NodeCount int    `json:"node_count"`
	LastError string `json:"last_error,omitempty"`
}

type DeviceRule struct {
	MAC          string `json:"mac"`
	Name         string `json:"name"`
	LastIP       string `json:"last_ip"`
	Slot         int    `json:"slot"` // 1..200
	Mode         string `json:"mode"` // default, direct, proxy, block
	NodeID       string `json:"node_id"`
	KillSwitch   bool   `json:"kill_switch"`
	BlockWebRTC  bool   `json:"block_webrtc"`
	Isolate      bool   `json:"isolate"`
	BlockAdminUI bool   `json:"block_admin_ui"`
}

type LiveDevice struct {
	MAC          string `json:"mac"`
	IP           string `json:"ip"`
	Hostname     string `json:"hostname"`
	Online       bool   `json:"online"`
	Slot         int    `json:"slot"`
	Mode         string `json:"mode"`
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name"`
	KillSwitch   bool   `json:"kill_switch"`
	BlockWebRTC  bool   `json:"block_webrtc"`
	Isolate      bool   `json:"isolate"`
	BlockAdminUI bool   `json:"block_admin_ui"`
}

type MeshConfig struct {
	Role        string `json:"role"`         // off, master, node
	MeshKey     string `json:"mesh_key"`     // pairing key (combined with ROM signature)
	NodeName    string `json:"node_name"`    // friendly node name
	Backhaul    string `json:"backhaul"`     // wired, wireless
	MasterIP    string `json:"master_ip"`    // e.g. 192.168.2.1
	RoamingRSSI int    `json:"roaming_rssi"` // e.g. -78
	SyncWiFi    bool   `json:"sync_wifi"`
}

type MeshClientInfo struct {
	MAC        string `json:"mac"`
	IP         string `json:"ip,omitempty"`
	Hostname   string `json:"hostname,omitempty"`
	Band       string `json:"band"`                 // "Wi-Fi 5G", "Wi-Fi 2.4G", "Dây LAN"
	RSSI       int    `json:"rssi"`                 // dBm (0 for LAN)
	Iface      string `json:"iface,omitempty"`      // ra0, rai0, eth2...
	NodeMAC    string `json:"node_mac,omitempty"`   // MAC of the Mesh unit this client is attached to
	NodeName   string `json:"node_name,omitempty"`  // Name of the Mesh unit (Master or Node)
	NodeRole   string `json:"node_role,omitempty"`  // "master" or "node"
	ProxyMode  string `json:"proxy_mode,omitempty"` // default, proxy, direct, block
	ProxyLabel string `json:"proxy_label,omitempty"`
}

type MeshPeer struct {
	MAC         string           `json:"mac"`
	Name        string           `json:"name"`
	IP          string           `json:"ip"`
	ROMVersion  string           `json:"rom_version"`
	Backhaul    string           `json:"backhaul"`
	LastSeen    string           `json:"last_seen"`
	LastUnix    int64            `json:"last_unix"`
	Online      bool             `json:"online"`
	ClientCount int              `json:"client_count"`
	Clients     []MeshClientInfo `json:"clients,omitempty"`
}

type OTAConfig struct {
	Mode             string `json:"mode"`               // "manual" or "auto"
	CheckInterval    int    `json:"check_interval"`     // hours: 1, 6, 12, 24
	AutoHour         int    `json:"auto_hour"`          // -1 = immediate, 0..23 = preferred hour
	UseProxyFallback bool   `json:"use_proxy_fallback"` // fallback to VPN proxy when WAN has no internet
}

type Config struct {
	Enabled           bool           `json:"enabled"`
	GlobalAPIsolation bool           `json:"global_ap_isolation"`
	GlobalBlockWebRTC bool           `json:"global_block_webrtc"`
	DefaultMode       string         `json:"default_mode"` // direct, proxy, block
	DefaultNodeID     string         `json:"default_node_id"`
	Nodes             []ProxyNode    `json:"nodes"`
	Subscriptions     []Subscription `json:"subscriptions"`
	Devices           []DeviceRule   `json:"devices"`
	Mesh              MeshConfig     `json:"mesh"`
	OTA               OTAConfig      `json:"ota"`
}

type AppState struct {
	mu                 sync.Mutex
	cfg                Config
	xrayRunning        bool
	activeOut          map[string]bool // outbound tags currently loaded in Xray
	activeIn           map[string]bool // inbound tags currently loaded in Xray
	activeRules        map[string]bool // rule tags currently loaded in Xray
	dnsMgr             *DNSProxyManager
	checking           bool
	checkProg          int
	checkTotal         int
	activeFWTag        string // "A" or "B" for atomic iptables chain swap
	lastAPIsoVal       string // cached iwpriv NoForwarding state to avoid redundant Wi-Fi ioctls
	meshPeers          map[string]*MeshPeer
	meshLastErr        string
	meshLinked         bool
	lastTimeSyncSource string
}

func defaultConfig() Config {
	return Config{
		Enabled:       true,
		DefaultMode:   "direct",
		Nodes:         []ProxyNode{},
		Subscriptions: []Subscription{},
		Devices:       []DeviceRule{},
		Mesh: MeshConfig{
			Role:        "off",
			MeshKey:     "VanKhanh2026",
			NodeName:    "MI-R3P-Mesh",
			Backhaul:    "wired",
			MasterIP:    "192.168.2.1",
			RoamingRSSI: -78,
			SyncWiFi:    true,
		},
		OTA: OTAConfig{
			Mode:             "manual",
			CheckInterval:    6,
			AutoHour:         -1,
			UseProxyFallback: true,
		},
	}
}

func loadConfig() Config {
	cfg := defaultConfig()
	data, err := os.ReadFile(ConfigPath)
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaultConfig()
	}
	if cfg.Nodes == nil {
		cfg.Nodes = []ProxyNode{}
	}
	if cfg.Subscriptions == nil {
		cfg.Subscriptions = []Subscription{}
	}
	if cfg.Devices == nil {
		cfg.Devices = []DeviceRule{}
	}
	for i := range cfg.Devices {
		if cfg.Devices[i].Mode == "" {
			cfg.Devices[i].Mode = "default"
		}
	}
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = "direct"
	}
	if cfg.Mesh.Role == "" {
		cfg.Mesh.Role = "off"
	}
	if cfg.Mesh.MeshKey == "" {
		cfg.Mesh.MeshKey = "VanKhanh2026"
	}
	if cfg.Mesh.Backhaul == "" {
		cfg.Mesh.Backhaul = "wired"
	}
	if cfg.Mesh.MasterIP == "" {
		cfg.Mesh.MasterIP = "192.168.2.1"
	}
	if cfg.Mesh.RoamingRSSI == 0 {
		cfg.Mesh.RoamingRSSI = -78
	}
	if cfg.OTA.Mode != "auto" && cfg.OTA.Mode != "manual" {
		cfg.OTA = defaultConfig().OTA
	}
	if cfg.OTA.CheckInterval < 1 || cfg.OTA.CheckInterval > 168 {
		cfg.OTA.CheckInterval = 6
	}
	if cfg.OTA.AutoHour < -1 || cfg.OTA.AutoHour > 23 {
		cfg.OTA.AutoHour = -1
	}
	return cfg
}

func saveConfig(cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(ConfigPath), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, ConfigPath); err != nil {
		return err
	}
	return nil
}

// syncLocalTimezone parses Padavan's POSIX TZ (/etc/TZ or nvram time_zone_x)
// because Go's time package on uClibc Linux without /etc/localtime falls back to UTC!
func syncLocalTimezone() {
	raw := ""
	if b, err := os.ReadFile("/etc/TZ"); err == nil {
		raw = strings.TrimSpace(string(b))
	}
	if raw == "" {
		if b, err := exec.Command("nvram", "get", "time_zone_x").Output(); err == nil {
			raw = strings.TrimSpace(string(b))
		}
	}
	if raw == "" {
		if b, err := exec.Command("nvram", "get", "time_zone").Output(); err == nil {
			raw = strings.TrimSpace(string(b))
		}
	}
	if raw == "" {
		raw = "UCT-7"
	}
	// Strip Padavan duplicate suffix like _1, _2 and DST tail
	if i := strings.Index(raw, "_"); i > 0 {
		raw = raw[:i]
	}
	if i := strings.Index(raw, ","); i > 0 {
		raw = raw[:i]
	}
	// Extract leading letters (zone name) and signed offset (POSIX sign is inverted: -7 => UTC+7)
	idx := 0
	for idx < len(raw) && ((raw[idx] >= 'A' && raw[idx] <= 'Z') || (raw[idx] >= 'a' && raw[idx] <= 'z')) {
		idx++
	}
	name := raw[:idx]
	if name == "" {
		name = "ICT"
	}
	rest := raw[idx:]
	// Keep only optional +/- and digits/./:
	end := 0
	if end < len(rest) && (rest[end] == '+' || rest[end] == '-') {
		end++
	}
	for end < len(rest) && ((rest[end] >= '0' && rest[end] <= '9') || rest[end] == ':' || rest[end] == '.') {
		end++
	}
	offStr := rest[:end]
	if offStr == "" {
		time.Local = time.FixedZone("ICT", 7*3600)
		return
	}
	sign := 1 // POSIX: positive number means WEST of UTC (-), negative number means EAST of UTC (+)
	if offStr[0] == '-' {
		sign = 1
		offStr = offStr[1:]
	} else if offStr[0] == '+' {
		sign = -1
		offStr = offStr[1:]
	} else {
		sign = -1
	}
	offStr = strings.ReplaceAll(offStr, ".", ":")
	parts := strings.Split(offStr, ":")
	hrs, _ := strconv.Atoi(parts[0])
	mins := 0
	if len(parts) > 1 {
		mins, _ = strconv.Atoi(parts[1])
	}
	offsetSec := sign * (hrs*3600 + mins*60)
	time.Local = time.FixedZone(name, offsetSec)
}
