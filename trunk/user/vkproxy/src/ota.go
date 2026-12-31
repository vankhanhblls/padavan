package main

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	OTARepoName        = "vankhanhblls/padavan"
	OTAManifestURL     = "https://github.com/vankhanhblls/padavan/releases/download/latest/manifest.json"
	OTABuildInfoPath   = "/etc_ro/vk_build_info"
	OTAFirmwarePath    = "/tmp/linux.trx"
	OTALastAttemptPath = "/etc/storage/vkproxy/ota_last_attempt"
	UBootIHMagic       = 0x27051956
)

type LocalBuildInfo struct {
	Target     string `json:"target"`
	ProductID  string `json:"productid"`
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	BuildTime  string `json:"build_time"`
	BuildEpoch int64  `json:"build_epoch"`
}

type OTATargetManifest struct {
	File       string `json:"file"`
	Size       int64  `json:"size"`
	MD5        string `json:"md5"`
	SHA256     string `json:"sha256"`
	URL        string `json:"url"`
	Version    string `json:"version,omitempty"`
	Commit     string `json:"commit,omitempty"`
	BuildTime  string `json:"build_time,omitempty"`
	BuildEpoch int64  `json:"build_epoch,omitempty"`
	Changelog  string `json:"changelog,omitempty"`
}

type OTAManifest struct {
	Repo       string                       `json:"repo"`
	Tag        string                       `json:"tag"`
	Version    string                       `json:"version"`
	Commit     string                       `json:"commit"`
	BuildTime  string                       `json:"build_time"`
	BuildEpoch int64                        `json:"build_epoch"`
	Changelog  string                       `json:"changelog"`
	Targets    map[string]OTATargetManifest `json:"targets"`
}

type OTAStatus struct {
	State           string         `json:"state"` // idle, checking, up_to_date, available, downloading, verifying, flashing, error
	Message         string         `json:"message"`
	Error           string         `json:"error,omitempty"`
	Via             string         `json:"via,omitempty"`
	LastChecked     string         `json:"last_checked,omitempty"`
	UpdateAvailable bool           `json:"update_available"`
	Local           LocalBuildInfo `json:"local"`
	RemoteVersion   string         `json:"remote_version,omitempty"`
	RemoteCommit    string         `json:"remote_commit,omitempty"`
	RemoteBuildTime string         `json:"remote_build_time,omitempty"`
	RemoteChangelog string         `json:"remote_changelog,omitempty"`
	RemoteFile      string         `json:"remote_file,omitempty"`
	RemoteSize      int64          `json:"remote_size,omitempty"`
	RemoteMD5       string         `json:"remote_md5,omitempty"`
	RemoteSHA256    string         `json:"remote_sha256,omitempty"`
	RemoteURL       string         `json:"remote_url,omitempty"`
	DownloadedBytes int64          `json:"downloaded_bytes"`
	TotalBytes      int64          `json:"total_bytes"`
	Percent         int            `json:"percent"`
	SpeedKBps       int            `json:"speed_kbps"`
}

type OTAManager struct {
	mu            sync.Mutex
	status        OTAStatus
	lastCheckUnix int64
}

var otaMgr = &OTAManager{
	status: OTAStatus{
		State:   "idle",
		Message: "Chưa kiểm tra cập nhật",
	},
}

func readLocalBuildInfo() LocalBuildInfo {
	info := LocalBuildInfo{}
	if b, err := os.ReadFile(OTABuildInfoPath); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(b)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			eq := strings.IndexByte(line, '=')
			if eq <= 0 {
				continue
			}
			k := strings.TrimSpace(line[:eq])
			v := strings.TrimSpace(line[eq+1:])
			switch k {
			case "target":
				info.Target = v
			case "productid":
				info.ProductID = v
			case "version":
				info.Version = v
			case "commit":
				info.Commit = v
			case "build_time":
				info.BuildTime = v
			case "build_epoch":
				info.BuildEpoch, _ = strconv.ParseInt(v, 10, 64)
			}
		}
	}
	if info.ProductID == "" {
		info.ProductID = strings.TrimSpace(runCmdOut("nvram", "get", "productid"))
	}
	if info.Target == "" {
		info.Target = info.ProductID
	}
	if info.Version == "" {
		info.Version = strings.TrimSpace(runCmdOut("nvram", "get", "firmver_sub"))
	}
	return info
}

func getFirmwareMTDSize() int64 {
	b, err := os.ReadFile("/proc/mtd")
	if err != nil {
		return 0
	}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, `"Firmware_Stub"`) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if sz, err := strconv.ParseInt(fields[1], 16, 64); err == nil {
				return sz
			}
		}
	}
	return 0
}

type otaProxyRoute struct {
	label     string
	socksAddr string
	tempNode  *ProxyNode // non-nil => spin up isolated temporary Xray SOCKS5 inbound/outbound
}

func collectOTAProxyRoutes() []otaProxyRoute {
	appState.mu.Lock()
	cfg := appState.cfg
	appState.mu.Unlock()

	var routes []otaProxyRoute
	seenNodeID := map[string]bool{}
	findName := func(id string) string {
		for _, n := range cfg.Nodes {
			if n.ID == id {
				if n.Name != "" {
					return n.Name
				}
				return fmt.Sprintf("%s:%d", n.Host, n.Port)
			}
		}
		return id
	}

	xrayUp := xrayAPIReady()

	// Priority 1: Active default Xray SOCKS5 inbound (127.0.0.1:12355)
	if xrayUp && cfg.Enabled && cfg.DefaultMode == "proxy" && cfg.DefaultNodeID != "" {
		seenNodeID[cfg.DefaultNodeID] = true
		routes = append(routes, otaProxyRoute{
			label:     "VPN Proxy (Mặc định: " + findName(cfg.DefaultNodeID) + ")",
			socksAddr: fmt.Sprintf("127.0.0.1:%d", DefaultSocks),
		})
	}

	// Priority 2: Active per-device Xray SOCKS5 inbounds (127.0.0.1:15000+slot)
	if xrayUp && cfg.Enabled {
		for _, dev := range cfg.Devices {
			if dev.Mode == "proxy" && dev.Slot > 0 && dev.NodeID != "" && !seenNodeID[dev.NodeID] {
				seenNodeID[dev.NodeID] = true
				routes = append(routes, otaProxyRoute{
					label:     "VPN Proxy (" + findName(dev.NodeID) + ")",
					socksAddr: fmt.Sprintf("127.0.0.1:%d", BaseSocksPort+dev.Slot),
				})
				if len(routes) >= 3 {
					break
				}
			}
		}
	}

	// Priority 3: Configured nodes via temporary isolated Xray SOCKS5 tunnel (preferring status=="ok", then untested)
	addTempNodes := func(wantStatus string) {
		for i := range cfg.Nodes {
			if len(routes) >= 5 {
				return
			}
			n := cfg.Nodes[i]
			if seenNodeID[n.ID] {
				continue
			}
			if wantStatus != "" && n.Status != wantStatus {
				continue
			}
			seenNodeID[n.ID] = true
			nc := n
			name := nc.Name
			if name == "" {
				name = fmt.Sprintf("%s:%d", nc.Host, nc.Port)
			}
			routes = append(routes, otaProxyRoute{
				label:    "VPN Proxy (" + name + ")",
				tempNode: &nc,
			})
		}
	}
	addTempNodes("ok")
	addTempNodes("untested")
	addTempNodes("")

	return routes
}

func startTempOTASocks(node ProxyNode) (socksAddr string, cleanup func(), err error) {
	appState.mu.Lock()
	err = appState.ensureXrayRunningLocked()
	appState.mu.Unlock()
	if err != nil {
		return "", nil, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	suffix := fmt.Sprintf("ota_%d_%d", time.Now().UnixNano()%1000000, rand.Intn(9999))
	inTag := "in_" + suffix
	outTag := "out_" + suffix
	ruleTag := "rule_" + suffix

	inFile, err := writeTempJSON("otai", map[string]interface{}{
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
		return "", nil, err
	}
	defer os.Remove(inFile)

	outFile, err := writeTempJSON("otao", map[string]interface{}{
		"outbounds": []interface{}{buildOutboundConfig(node, outTag)},
	})
	if err != nil {
		return "", nil, err
	}
	defer os.Remove(outFile)

	ruleFile, err := writeTempJSON("otar", map[string]interface{}{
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
		return "", nil, err
	}
	defer os.Remove(ruleFile)

	appState.mu.Lock()
	_, e1 := runXrayAPI("ado", "--server="+XrayAPIServer, outFile)
	_, e2 := runXrayAPI("adi", "--server="+XrayAPIServer, inFile)
	_, e3 := runXrayAPI("adrules", "--server="+XrayAPIServer, "-append", ruleFile)
	appState.mu.Unlock()

	cleanup = func() {
		appState.mu.Lock()
		_, _ = runXrayAPI("rmrules", "--server="+XrayAPIServer, ruleTag)
		_, _ = runXrayAPI("rmi", "--server="+XrayAPIServer, inTag)
		_, _ = runXrayAPI("rmo", "--server="+XrayAPIServer, outTag)
		appState.mu.Unlock()
	}

	if e1 != nil || e2 != nil || e3 != nil {
		cleanup()
		return "", nil, fmt.Errorf("không tạo được tunnel VPN Proxy tạm")
	}

	return fmt.Sprintf("127.0.0.1:%d", port), cleanup, nil
}

func newDirectHTTPClient(connectTimeout, totalTimeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: totalTimeout,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   connectTimeout,
				KeepAlive: 15 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   connectTimeout,
			ResponseHeaderTimeout: connectTimeout + 4*time.Second,
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
			DisableKeepAlives:     true,
		},
	}
}

func newSocksHTTPClient(socksAddr string, connectTimeout, totalTimeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: totalTimeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialSocks5(ctx, socksAddr, addr)
			},
			TLSHandshakeTimeout:   connectTimeout,
			ResponseHeaderTimeout: connectTimeout + 6*time.Second,
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
			DisableKeepAlives:     true,
		},
	}
}

// openURLWithFallback tries Direct WAN first; if Direct fails and useProxyFallback is true,
// automatically retries through active/configured VPN Proxy (Xray SOCKS5) without altering any device rules.
func openURLWithFallback(rawURL string, useProxyFallback bool, isDownload bool) (resp *http.Response, via string, cleanup func(), err error) {
	noop := func() {}
	connectTimeout := 6 * time.Second
	totalTimeout := 10 * time.Second
	if isDownload {
		connectTimeout = 12 * time.Second
		totalTimeout = 0 // streaming download governed by response header + chunk reads
	}

	doGet := func(cl *http.Client) (*http.Response, error) {
		req, rerr := http.NewRequest("GET", rawURL, nil)
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("User-Agent", "VanKhanh-Padavan-OTA/1.0")
		req.Header.Set("Cache-Control", "no-cache")
		r, rerr := cl.Do(req)
		if rerr != nil {
			return nil, rerr
		}
		if r.StatusCode != http.StatusOK {
			_ = r.Body.Close()
			return nil, fmt.Errorf("HTTP %d", r.StatusCode)
		}
		return r, nil
	}

	// 1. Try Direct WAN first
	r, directErr := doGet(newDirectHTTPClient(connectTimeout, totalTimeout))
	if directErr == nil {
		return r, "Mạng trực tiếp", noop, nil
	}

	if !useProxyFallback {
		return nil, "", noop, fmt.Errorf("không thể kết nối tới máy chủ hệ thống")
	}

	// 2. Fallback to VPN Proxy
	routes := collectOTAProxyRoutes()
	if len(routes) == 0 {
		return nil, "", noop, fmt.Errorf("mạng chính chưa có Internet và chưa có VPN Proxy dự phòng")
	}

	logApp("OTA: Mạng chính thất bại (%v), chuyển sang kiểm tra qua VPN Proxy...", directErr)
	var lastProxyErr error
	for _, rt := range routes {
		socksAddr := rt.socksAddr
		cln := noop
		if rt.tempNode != nil {
			addr, cfn, terr := startTempOTASocks(*rt.tempNode)
			if terr != nil {
				lastProxyErr = terr
				continue
			}
			socksAddr = addr
			cln = cfn
		}
		pr, perr := doGet(newSocksHTTPClient(socksAddr, connectTimeout+2*time.Second, totalTimeout))
		if perr == nil {
			return pr, rt.label, cln, nil
		}
		cln()
		lastProxyErr = perr
	}

	logApp("OTA: VPN Proxy dự phòng cũng thất bại (%v)", lastProxyErr)
	return nil, "", noop, fmt.Errorf("không thể kết nối máy chủ hệ thống qua mạng chính và VPN Proxy")
}

func (m *OTAManager) GetStatus() OTAStatus {
	m.mu.Lock()
	st := m.status
	m.mu.Unlock()
	if st.Local.Target == "" {
		st.Local = readLocalBuildInfo()
	}
	return st
}

func (m *OTAManager) CheckForUpdate() OTAStatus {
	local := readLocalBuildInfo()

	m.mu.Lock()
	if m.status.State == "downloading" || m.status.State == "verifying" || m.status.State == "flashing" {
		st := m.status
		m.mu.Unlock()
		return st
	}
	m.status.Local = local
	m.status.State = "checking"
	m.status.Message = "Đang kiểm tra bản cập nhật từ hệ thống..."
	m.status.Error = ""
	m.mu.Unlock()

	appState.mu.Lock()
	useProxy := appState.cfg.OTA.UseProxyFallback
	appState.mu.Unlock()

	resp, via, cleanup, err := openURLWithFallback(OTAManifestURL, useProxy, false)
	defer cleanup()
	nowStr := time.Now().Format("02/01/2006 15:04:05")
	if err != nil {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Message = "Kiểm tra cập nhật thất bại"
		m.status.Error = err.Error()
		m.status.LastChecked = nowStr
		m.lastCheckUnix = time.Now().Unix()
		st := m.status
		m.mu.Unlock()
		logApp("OTA kiểm tra thất bại: %v", err)
		return st
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Message = "Không thể đọc thông tin cập nhật từ hệ thống"
		m.status.Error = "Vui lòng thử lại sau"
		m.status.Via = via
		m.status.LastChecked = nowStr
		m.lastCheckUnix = time.Now().Unix()
		st := m.status
		m.mu.Unlock()
		return st
	}

	var mf OTAManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Message = "Thông tin cập nhật từ hệ thống không hợp lệ"
		m.status.Error = "Vui lòng thử lại sau"
		m.status.Via = via
		m.status.LastChecked = nowStr
		m.lastCheckUnix = time.Now().Unix()
		st := m.status
		m.mu.Unlock()
		return st
	}

	tgt, ok := mf.Targets[local.Target]
	if !ok {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Message = "Chưa có bản cập nhật dành cho thiết bị này"
		m.status.Error = ""
		m.status.Via = via
		m.status.LastChecked = nowStr
		m.lastCheckUnix = time.Now().Unix()
		st := m.status
		m.mu.Unlock()
		return st
	}

	remoteVer := tgt.Version
	if remoteVer == "" {
		remoteVer = mf.Version
	}
	remoteCommit := tgt.Commit
	if remoteCommit == "" {
		remoteCommit = mf.Commit
	}
	remoteBuildTime := tgt.BuildTime
	if remoteBuildTime == "" {
		remoteBuildTime = mf.BuildTime
	}
	remoteEpoch := tgt.BuildEpoch
	if remoteEpoch == 0 {
		remoteEpoch = mf.BuildEpoch
	}
	remoteChangelog := tgt.Changelog
	if remoteChangelog == "" {
		remoteChangelog = mf.Changelog
	}

	updateAvail := false
	if local.Commit != "" && local.Commit != "unknown" && remoteCommit != "" {
		if !strings.EqualFold(remoteCommit, local.Commit) {
			if local.BuildEpoch > 0 && remoteEpoch > 0 {
				updateAvail = remoteEpoch > local.BuildEpoch
			} else {
				updateAvail = true
			}
		}
	} else if remoteVer != "" && remoteVer != local.Version {
		updateAvail = true
	} else if remoteEpoch > 0 && local.BuildEpoch > 0 && remoteEpoch > local.BuildEpoch {
		updateAvail = true
	}

	m.mu.Lock()
	m.status.Local = local
	m.status.Via = via
	m.status.LastChecked = nowStr
	m.lastCheckUnix = time.Now().Unix()
	m.status.UpdateAvailable = updateAvail
	m.status.RemoteVersion = remoteVer
	m.status.RemoteCommit = remoteCommit
	m.status.RemoteBuildTime = remoteBuildTime
	m.status.RemoteChangelog = remoteChangelog
	m.status.RemoteFile = tgt.File
	m.status.RemoteSize = tgt.Size
	m.status.RemoteMD5 = strings.ToLower(strings.TrimSpace(tgt.MD5))
	m.status.RemoteSHA256 = strings.ToLower(strings.TrimSpace(tgt.SHA256))
	m.status.RemoteURL = tgt.URL
	m.status.Error = ""
	if updateAvail {
		m.status.State = "available"
		m.status.Message = fmt.Sprintf("Đã có phiên bản hệ thống mới (%s)", remoteVer)
	} else {
		m.status.State = "up_to_date"
		m.status.Message = "Hệ thống đang chạy phiên bản mới nhất"
	}
	st := m.status
	m.mu.Unlock()

	logApp("OTA kiểm tra xong qua [%s]: local=%s(%s), remote=%s(%s), update=%v",
		via, local.Version, local.Commit, remoteVer, remoteCommit, updateAvail)
	return st
}

// verifyUBootTRX performs the exact same U-Boot image_header_t + ProductID + Header/Body CRC32 checks
// as Padavan httpd upload.c (streaming body in 32KB chunks to stay well under memory limits).
func verifyUBootTRX(path string, expectedProductID string, maxMTDSize int64) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("không mở được tệp firmware: %v", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return err
	}
	fileSize := fi.Size()
	if fileSize < 64+2*1024*1024 {
		return fmt.Errorf("tệp firmware quá nhỏ (%d bytes)", fileSize)
	}
	if maxMTDSize > 0 && fileSize > maxMTDSize {
		return fmt.Errorf("tệp firmware (%d bytes) vượt quá dung lượng phân vùng Flash (%d bytes)", fileSize, maxMTDSize)
	}

	hdr := make([]byte, 64)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return fmt.Errorf("không đọc được header firmware: %v", err)
	}

	magic := binary.BigEndian.Uint32(hdr[0:4])
	if magic != UBootIHMagic {
		return fmt.Errorf("header firmware không hợp lệ (magic 0x%08x)", magic)
	}

	ihHcrc := binary.BigEndian.Uint32(hdr[4:8])
	ihSize := int64(binary.BigEndian.Uint32(hdr[12:16]))
	ihDcrc := binary.BigEndian.Uint32(hdr[24:28])

	// Verify ProductID at offset 36 (max 12 chars, identical to httpd upload.c)
	if expectedProductID != "" {
		pidLen := len(expectedProductID)
		if pidLen > 12 {
			pidLen = 12
		}
		gotPID := string(hdr[36 : 36+pidLen])
		if gotPID != expectedProductID[:pidLen] {
			return fmt.Errorf("sai mã dòng máy trong firmware: nhận %q, cần %q", gotPID, expectedProductID[:pidLen])
		}
	}

	// Verify Header CRC32
	hdrCopy := make([]byte, 64)
	copy(hdrCopy, hdr)
	hdrCopy[4], hdrCopy[5], hdrCopy[6], hdrCopy[7] = 0, 0, 0, 0
	if crc32.ChecksumIEEE(hdrCopy) != ihHcrc {
		return fmt.Errorf("lỗi CRC32 header firmware")
	}

	if ihSize <= 0 || ihSize > fileSize-64 {
		return fmt.Errorf("kích thước dữ liệu firmware không khớp (%d vs %d)", ihSize, fileSize-64)
	}

	// Streaming Body CRC32
	bodyCRC := crc32.NewIEEE()
	if _, err := io.CopyN(bodyCRC, f, ihSize); err != nil {
		return fmt.Errorf("lỗi đọc dữ liệu thân firmware: %v", err)
	}
	if bodyCRC.Sum32() != ihDcrc {
		return fmt.Errorf("lỗi CRC32 thân firmware (tệp bị hỏng khi tải)")
	}

	return nil
}

func prepareTmpForFlash(requiredBytes int64) error {
	_ = os.Remove(OTAFirmwarePath)
	_ = os.Remove("/tmp/usb.log")
	_ = os.Remove("/tmp/syscmd.log")
	_ = os.RemoveAll("/tmp/xupnpd-cache")
	_ = os.RemoveAll("/tmp/xupnpd-feeds")

	// Copy mtd_write into RAM (/tmp/mtd_write) exactly as httpd upload.c does before flash_firmware!
	src, err := os.ReadFile("/bin/mtd_write")
	if err != nil {
		return fmt.Errorf("không tìm thấy /bin/mtd_write: %v", err)
	}
	if err := os.WriteFile("/tmp/mtd_write", src, 0755); err != nil {
		return fmt.Errorf("không chép được /tmp/mtd_write: %v", err)
	}
	_ = os.WriteFile("/proc/sys/vm/drop_caches", []byte("1\n"), 0644)

	var st syscall.Statfs_t
	if err := syscall.Statfs("/tmp", &st); err == nil {
		avail := int64(st.Bavail) * int64(st.Bsize)
		if requiredBytes > 0 && avail < requiredBytes+2*1024*1024 {
			return fmt.Errorf("bộ nhớ /tmp không đủ (còn %.1f MB, cần %.1f MB)",
				float64(avail)/1048576.0, float64(requiredBytes+2*1024*1024)/1048576.0)
		}
	}
	return nil
}

func triggerPadavanFlashFirmware() error {
	_ = os.MkdirAll("/tmp/rc_action_incomplete", 0755)
	_ = os.MkdirAll("/tmp/rc_notification", 0755)
	if err := os.WriteFile("/tmp/rc_action_incomplete/flash_firmware", []byte{}, 0644); err != nil {
		return err
	}
	if err := os.WriteFile("/tmp/rc_notification/flash_firmware", []byte{}, 0644); err != nil {
		return err
	}
	return syscall.Kill(1, syscall.SIGUSR1)
}

func readLastAttemptedCommit() string {
	b, err := os.ReadFile(OTALastAttemptPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writeLastAttemptedCommit(commit string) {
	if commit == "" {
		return
	}
	_ = os.MkdirAll(StorageDir, 0755)
	_ = os.WriteFile(OTALastAttemptPath, []byte(commit+"\n"), 0644)
	_ = exec.Command("/sbin/mtd_storage.sh", "save").Run()
}

func (m *OTAManager) StartUpgrade(force bool) error {
	m.mu.Lock()
	if m.status.State == "downloading" || m.status.State == "verifying" || m.status.State == "flashing" {
		m.mu.Unlock()
		return fmt.Errorf("quá trình cập nhật đang chạy")
	}
	m.status.State = "downloading"
	m.status.Message = "Đang chuẩn bị tải bản cập nhật..."
	m.status.Error = ""
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = m.status.RemoteSize
	m.status.Percent = 0
	m.status.SpeedKBps = 0
	m.mu.Unlock()

	go m.runUpgradeWorker(force)
	return nil
}

func (m *OTAManager) setUpgradeError(msg string) {
	_ = os.Remove(OTAFirmwarePath)
	m.mu.Lock()
	m.status.State = "error"
	m.status.Message = "Cập nhật thất bại"
	m.status.Error = msg
	m.mu.Unlock()
	logApp("OTA cập nhật thất bại: %s", msg)
}

func (m *OTAManager) runUpgradeWorker(force bool) {
	m.mu.Lock()
	hasURL := m.status.RemoteURL != ""
	avail := m.status.UpdateAvailable
	m.mu.Unlock()

	if !hasURL {
		// Temporarily reset state so CheckForUpdate runs cleanly
		m.mu.Lock()
		m.status.State = "idle"
		m.mu.Unlock()
		st := m.CheckForUpdate()
		if st.State == "error" {
			return
		}
		avail = st.UpdateAvailable
	}

	if !avail && !force {
		m.mu.Lock()
		m.status.State = "up_to_date"
		m.status.Message = "Hệ thống đã ở phiên bản mới nhất"
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	dlURL := m.status.RemoteURL
	expSize := m.status.RemoteSize
	expMD5 := m.status.RemoteMD5
	expSHA256 := m.status.RemoteSHA256
	remoteCommit := m.status.RemoteCommit
	local := m.status.Local
	m.status.State = "downloading"
	m.status.Message = "Đang kết nối tải bản cập nhật hệ thống..."
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = expSize
	m.status.Percent = 0
	m.mu.Unlock()

	mtdSize := getFirmwareMTDSize()
	if mtdSize > 0 && expSize > mtdSize {
		m.setUpgradeError("Bản cập nhật vượt quá dung lượng bộ nhớ của thiết bị")
		return
	}
	if err := prepareTmpForFlash(expSize); err != nil {
		m.setUpgradeError("Bộ nhớ tạm không đủ để tải bản cập nhật, vui lòng khởi động lại thiết bị rồi thử lại")
		return
	}

	appState.mu.Lock()
	useProxy := appState.cfg.OTA.UseProxyFallback
	appState.mu.Unlock()

	resp, via, cleanup, err := openURLWithFallback(dlURL, useProxy, true)
	if err != nil {
		cleanup()
		m.setUpgradeError("Không tải được bản cập nhật: " + err.Error())
		return
	}
	defer cleanup()
	defer resp.Body.Close()

	total := expSize
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	m.mu.Lock()
	m.status.Via = via
	m.status.TotalBytes = total
	m.status.Message = "Đang tải bản cập nhật qua " + via + "..."
	m.mu.Unlock()

	outFile, err := os.Create(OTAFirmwarePath)
	if err != nil {
		m.setUpgradeError("Không tạo được tệp tạm /tmp/linux.trx: " + err.Error())
		return
	}

	md5Hash := md5.New()
	shaHash := sha256.New()
	buf := make([]byte, 32*1024)
	var written int64
	startTime := time.Now()
	lastTick := startTime

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := outFile.Write(buf[:n]); werr != nil {
				_ = outFile.Close()
				m.setUpgradeError("Lỗi ghi tệp firmware vào /tmp: " + werr.Error())
				return
			}
			_, _ = md5Hash.Write(buf[:n])
			_, _ = shaHash.Write(buf[:n])
			written += int64(n)

			now := time.Now()
			if now.Sub(lastTick) >= 350*time.Millisecond || rerr == io.EOF {
				lastTick = now
				elapsed := now.Sub(startTime).Seconds()
				kbps := 0
				if elapsed > 0.1 {
					kbps = int(float64(written) / 1024.0 / elapsed)
				}
				pct := 0
				if total > 0 {
					pct = int((written * 100) / total)
					if pct > 100 {
						pct = 100
					}
				}
				m.mu.Lock()
				m.status.DownloadedBytes = written
				m.status.TotalBytes = total
				m.status.Percent = pct
				m.status.SpeedKBps = kbps
				m.mu.Unlock()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = outFile.Close()
			m.setUpgradeError("Tải Firmware bị gián đoạn: " + rerr.Error())
			return
		}
	}
	_ = outFile.Sync()
	_ = outFile.Close()

	// Phase 2: 4-Layer Integrity Verification
	m.mu.Lock()
	m.status.State = "verifying"
	m.status.Percent = 100
	m.status.Message = "Đang kiểm tra tính toàn vẹn của bản cập nhật..."
	m.mu.Unlock()

	if expSize > 0 && written != expSize {
		m.setUpgradeError("Tệp cập nhật tải về chưa đầy đủ, vui lòng thử lại")
		return
	}

	gotMD5 := hex.EncodeToString(md5Hash.Sum(nil))
	if expMD5 != "" && !strings.EqualFold(gotMD5, expMD5) {
		m.setUpgradeError("Tệp cập nhật bị lỗi trong quá trình tải, vui lòng thử lại")
		return
	}

	gotSHA := hex.EncodeToString(shaHash.Sum(nil))
	if expSHA256 != "" && !strings.EqualFold(gotSHA, expSHA256) {
		m.setUpgradeError("Tệp cập nhật không khớp kiểm tra an toàn, vui lòng thử lại")
		return
	}

	if err := verifyUBootTRX(OTAFirmwarePath, local.ProductID, mtdSize); err != nil {
		m.setUpgradeError("Tệp cập nhật không tương thích hoặc bị hỏng")
		return
	}

	// Phase 3: Verified! Record attempt & trigger native Padavan flash_firmware
	m.mu.Lock()
	m.status.State = "flashing"
	m.status.Message = "Kiểm tra hoàn tất! Đang cài đặt bản cập nhật hệ thống, vui lòng không tắt nguồn..."
	m.mu.Unlock()

	logApp("OTA xác thực thành công (%s, %d bytes, MD5=%s). Đang tiến hành nạp Firmware...", local.Target, written, gotMD5)
	writeLastAttemptedCommit(remoteCommit)

	// Give Web UI poller time to receive "flashing" state and show upgrade countdown overlay
	time.Sleep(1500 * time.Millisecond)

	if err := triggerPadavanFlashFirmware(); err != nil {
		m.setUpgradeError("Không kích hoạt được tiến trình nạp Flash: " + err.Error())
		return
	}
}

// startAutoOTALoop runs in background inside vkproxy-ctl daemon:
// periodically checks GitHub (WAN Direct -> VPN Proxy fallback) and auto-updates when Mode == "auto".
func startAutoOTALoop() {
	go func() {
		// Wait 90s after boot so WAN/PPPoE/4G/VPN Proxy are settled
		time.Sleep(90 * time.Second)

		for {
			appState.mu.Lock()
			otaCfg := appState.cfg.OTA
			appState.mu.Unlock()

			intervalSec := int64(otaCfg.CheckInterval) * 3600
			if intervalSec < 3600 {
				intervalSec = 6 * 3600
			}

			otaMgr.mu.Lock()
			lastUnix := otaMgr.lastCheckUnix
			curState := otaMgr.status.State
			otaMgr.mu.Unlock()

			now := time.Now()
			shouldCheck := (otaCfg.Mode == "auto") &&
				(curState != "downloading" && curState != "verifying" && curState != "flashing") &&
				(lastUnix == 0 || (now.Unix()-lastUnix) >= intervalSec)

			if shouldCheck {
				st := otaMgr.CheckForUpdate()
				if st.UpdateAvailable && otaCfg.Mode == "auto" {
					hourOK := (otaCfg.AutoHour < 0) || (time.Now().Hour() == otaCfg.AutoHour)
					if hourOK && st.RemoteCommit != "" && !strings.EqualFold(st.RemoteCommit, readLastAttemptedCommit()) {
						logApp("OTA Tự động: phát hiện bản mới %s (%s), bắt đầu tự cập nhật...", st.RemoteVersion, st.RemoteCommit)
						_ = otaMgr.StartUpgrade(false)
					}
				}
			}

			time.Sleep(15 * time.Minute)
		}
	}()
}
