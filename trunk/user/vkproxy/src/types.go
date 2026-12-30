package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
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
	BaseRedirPort = 13000
	BaseDNSPort   = 14000
	DefaultRedir  = 12345
	DefaultDNS    = 12353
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
	Mode         string `json:"mode"` // direct, proxy, block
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

type Config struct {
	Enabled           bool           `json:"enabled"`
	GlobalAPIsolation bool           `json:"global_ap_isolation"`
	GlobalBlockWebRTC bool           `json:"global_block_webrtc"`
	DefaultMode       string         `json:"default_mode"` // direct, proxy, block
	DefaultNodeID     string         `json:"default_node_id"`
	Nodes             []ProxyNode    `json:"nodes"`
	Subscriptions     []Subscription `json:"subscriptions"`
	Devices           []DeviceRule   `json:"devices"`
}

type AppState struct {
	mu           sync.Mutex
	cfg          Config
	xrayRunning  bool
	activeOut    map[string]bool // outbound tags currently loaded in Xray
	activeIn     map[string]bool // inbound tags currently loaded in Xray
	activeRules  map[string]bool // rule tags currently loaded in Xray
	checking     bool
	checkProg    int
	checkTotal   int
	activeFWTag  string // "A" or "B" for atomic iptables chain swap
}

func defaultConfig() Config {
	return Config{
		Enabled:       true,
		DefaultMode:   "direct",
		Nodes:         []ProxyNode{},
		Subscriptions: []Subscription{},
		Devices:       []DeviceRule{},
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
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = "direct"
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
