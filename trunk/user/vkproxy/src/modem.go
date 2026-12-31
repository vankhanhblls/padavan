package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

var (
	modemMu        sync.Mutex
	cachedATPort   string
	gsm7DefaultTbl = []rune(
		"@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà",
	)
	gsm7ExtMap = map[byte]rune{
		0x0A: '\f',
		0x14: '^',
		0x28: '{',
		0x29: '}',
		0x2F: '\\',
		0x3C: '[',
		0x3D: '~',
		0x3E: ']',
		0x40: '|',
		0x65: '€',
	}
	reHexLine = regexp.MustCompile(`^[0-9A-Fa-f]{16,}$`)
)

type ModemStatus struct {
	Connected     bool     `json:"connected"`
	Port          string   `json:"port"`
	Ports         []string `json:"ports"`
	Manufacturer  string   `json:"manufacturer"`
	Model         string   `json:"model"`
	IMEI          string   `json:"imei"`
	SimStatus     string   `json:"sim_status"`
	Operator      string   `json:"operator"`
	NetType       string   `json:"net_type"`
	CSQ           int      `json:"csq"`
	RSSI          int      `json:"rssi"`
	SignalBars    int      `json:"signal_bars"`
	SignalPercent int      `json:"signal_percent"`
	RSRP          string   `json:"rsrp"`
	RSRQ          string   `json:"rsrq"`
	SINR          string   `json:"sinr"`
	Band          string   `json:"band"`
	CellID        string   `json:"cell_id"`
	TempC         string   `json:"temp_c"`
	ModemTime     string   `json:"modem_time"`
	Error         string   `json:"error,omitempty"`
}

type SMSMessage struct {
	Indices   []int  `json:"indices"`
	Index     int    `json:"index"`
	Storage   string `json:"storage,omitempty"`
	Sender    string `json:"sender"`
	Timestamp string `json:"timestamp"`
	Text      string `json:"text"`
	Unread    bool   `json:"unread"`
}

type IfaceStat struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	RxBytes uint64 `json:"rx_bytes"`
	TxBytes uint64 `json:"tx_bytes"`
	Up      bool   `json:"up"`
}

func listSerialPorts() []string {
	var ports []string
	for _, pat := range []string{"/dev/ttyUSB*", "/dev/ttyACM*"} {
		matches, _ := filepath.Glob(pat)
		ports = append(ports, matches...)
	}
	sort.Strings(ports)
	return ports
}

func readUntilATDone(f *os.File, timeoutMs int, stopOnPrompt bool) (string, error) {
	doneCh := make(chan string, 1)
	errCh := make(chan error, 1)

	go func() {
		buf := make([]byte, 4096)
		var sb strings.Builder
		deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		for time.Now().Before(deadline) {
			n, rerr := f.Read(buf)
			if n > 0 {
				sb.Write(buf[:n])
				cur := sb.String()
				if strings.Contains(cur, "\nOK\r") || strings.Contains(cur, "\nOK\n") ||
					strings.HasSuffix(strings.TrimSpace(cur), "OK") ||
					strings.Contains(cur, "\nERROR") || strings.Contains(cur, "+CMS ERROR") ||
					strings.Contains(cur, "+CME ERROR") || strings.Contains(cur, "COMMAND NOT SUPPORT") {
					doneCh <- cur
					return
				}
				if stopOnPrompt && (strings.Contains(cur, "\n>") || strings.Contains(cur, "> ") || strings.HasSuffix(strings.TrimSpace(cur), ">")) {
					doneCh <- cur
					return
				}
			}
			if rerr != nil {
				errCh <- rerr
				return
			}
		}
		doneCh <- sb.String()
	}()

	select {
	case out := <-doneCh:
		return out, nil
	case err := <-errCh:
		return "", err
	case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
		return "", fmt.Errorf("hết thời gian chờ phản hồi")
	}
}

func sendAT(port string, cmd string, timeoutMs int) (string, error) {
	if port == "" {
		return "", fmt.Errorf("không có cổng AT")
	}
	_ = exec.Command("stty", "-F", port, "115200", "raw", "-echo", "-echoe", "-echok", "-crtscts").Run()

	f, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if _, err := f.WriteString(cmd + "\r"); err != nil {
		return "", err
	}

	out, err := readUntilATDone(f, timeoutMs, true)
	if err != nil {
		_ = f.Close()
		return "", fmt.Errorf("%v (%s)", err, port)
	}
	return out, nil
}

// sendATTwoStage keeps the SAME serial file descriptor open across AT+CMGS -> ">" prompt -> payload+\x1a!
// Closing & reopening the fd between stages cancels CMGS on Dell DW5821e, Sierra, Fibocom, Huawei & SIMCom!
func sendATTwoStage(port string, cmd1 string, payload string, timeout1Ms int, timeout2Ms int) (string, error) {
	if port == "" {
		return "", fmt.Errorf("không có cổng AT")
	}
	_ = exec.Command("stty", "-F", port, "115200", "raw", "-echo", "-echoe", "-echok", "-crtscts").Run()

	f, err := os.OpenFile(port, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if _, err := f.WriteString(cmd1 + "\r"); err != nil {
		return "", err
	}
	out1, err := readUntilATDone(f, timeout1Ms, true)
	if err != nil || !strings.Contains(out1, ">") {
		_, _ = f.WriteString("\x1b") // ESC abort if stuck
		if err != nil {
			return out1, fmt.Errorf("không nhận được dấu nhắc '>' từ modem: %v", err)
		}
		return out1, fmt.Errorf("modem từ chối lệnh gửi SMS: %s", strings.TrimSpace(out1))
	}

	// Small settle delay for slower Qualcomm/Intel AT parsers
	time.Sleep(80 * time.Millisecond)

	if _, err := f.WriteString(payload + "\x1a"); err != nil {
		return "", err
	}
	out2, err := readUntilATDone(f, timeout2Ms, false)
	if err != nil {
		return out2, fmt.Errorf("hết thời gian chờ xác nhận gửi SMS: %v", err)
	}
	if strings.Contains(out2, "ERROR") {
		return out2, fmt.Errorf("modem báo lỗi khi gửi SMS: %s", strings.TrimSpace(out2))
	}
	return out2, nil
}

func detectATPortLocked(override string) (string, []string) {
	ports := listSerialPorts()
	if override != "" {
		for _, p := range ports {
			if p == override {
				if out, err := sendAT(p, "AT", 800); err == nil && strings.Contains(out, "OK") {
					cachedATPort = p
					return p, ports
				}
			}
		}
	}
	if cachedATPort != "" {
		for _, p := range ports {
			if p == cachedATPort {
				if out, err := sendAT(p, "AT", 700); err == nil && strings.Contains(out, "OK") {
					return p, ports
				}
			}
		}
		cachedATPort = ""
	}
	// Prefer typical AT ports across Quectel (ttyUSB2), Sierra/DW5821e (ttyUSB2/1/0), Fibocom (ttyACM0/ttyUSB2)
	order := append([]string{}, ports...)
	sort.SliceStable(order, func(i, j int) bool {
		score := func(p string) int {
			switch {
			case strings.HasSuffix(p, "ttyUSB2"):
				return 1
			case strings.HasSuffix(p, "ttyUSB1"):
				return 2
			case strings.HasSuffix(p, "ttyUSB3"):
				return 3
			case strings.HasSuffix(p, "ttyACM0"):
				return 4
			case strings.HasSuffix(p, "ttyACM2"):
				return 5
			case strings.HasSuffix(p, "ttyUSB0"):
				return 6
			default:
				return 10
			}
		}
		return score(order[i]) < score(order[j])
	})

	// Prefer a port that responds to BOTH AT and AT+CGMI/AT+CPIN? (avoid NMEA GPS echo ports)
	fallback := ""
	for _, p := range order {
		if out, err := sendAT(p, "AT", 700); err == nil && strings.Contains(out, "OK") {
			if fallback == "" {
				fallback = p
			}
			if out2, err2 := sendAT(p, "AT+CPMS?", 700); err2 == nil && (strings.Contains(out2, "+CPMS:") || strings.Contains(out2, "OK")) {
				cachedATPort = p
				return p, ports
			}
		}
	}
	if fallback != "" {
		cachedATPort = fallback
		return fallback, ports
	}
	return "", ports
}

func isURCLine(l string) bool {
	for _, pfx := range []string{"^RSSI:", "^MODE:", "^DSFLOWRPT:", "^BOOT:", "^SRVST:", "+QIND:", "+CREG:", "+CGREG:", "+CEREG:", "+CGEV:", "+CMTI:"} {
		if strings.HasPrefix(l, pfx) {
			return true
		}
	}
	return false
}

func cleanATValue(out, cmdPrefix string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || l == "OK" || l == "ERROR" || strings.HasPrefix(l, "AT") || isURCLine(l) {
			continue
		}
		if cmdPrefix != "" && strings.HasPrefix(l, cmdPrefix) {
			return strings.TrimSpace(strings.TrimPrefix(l, cmdPrefix))
		}
		if cmdPrefix == "" {
			return l
		}
	}
	return ""
}

func parseSignalFromCSQ(csq int) (rssi, bars, pct int) {
	if csq < 0 || csq > 31 || csq == 99 {
		return -113, 0, 0
	}
	rssi = -113 + csq*2
	pct = (csq * 100) / 31
	if pct > 100 {
		pct = 100
	}
	switch {
	case csq >= 24:
		bars = 5
	case csq >= 18:
		bars = 4
	case csq >= 12:
		bars = 3
	case csq >= 6:
		bars = 2
	case csq >= 1:
		bars = 1
	default:
		bars = 0
	}
	return rssi, bars, pct
}

func getModemStatus(portOverride string) ModemStatus {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, ports := detectATPortLocked(portOverride)
	st := ModemStatus{
		Port:  port,
		Ports: ports,
	}
	if port == "" {
		st.Error = "Chưa phát hiện card/USB 4G-5G có cổng AT (hãy thử bấm nút Fix USB ở trên!)"
		return st
	}
	st.Connected = true

	if out, err := sendAT(port, "AT+CGMI", 800); err == nil {
		st.Manufacturer = strings.TrimSpace(strings.TrimPrefix(cleanATValue(out, ""), "+CGMI:"))
	}
	if out, err := sendAT(port, "AT+CGMM", 800); err == nil {
		st.Model = strings.TrimSpace(strings.TrimPrefix(cleanATValue(out, ""), "+CGMM:"))
	}
	if out, err := sendAT(port, "AT+CGSN", 800); err == nil {
		st.IMEI = strings.TrimSpace(strings.TrimPrefix(cleanATValue(out, ""), "+CGSN:"))
	}
	if out, err := sendAT(port, "AT+CPIN?", 800); err == nil {
		v := cleanATValue(out, "+CPIN:")
		switch {
		case strings.Contains(v, "READY"):
			st.SimStatus = "SIM sẵn sàng"
		case strings.Contains(v, "SIM PIN"):
			st.SimStatus = "Yêu cầu mã PIN"
		case strings.Contains(out, "ERROR"):
			st.SimStatus = "Không có SIM"
		default:
			st.SimStatus = v
		}
	}

	// Operator & Access Technology
	if out, err := sendAT(port, "AT+COPS?", 1200); err == nil {
		v := cleanATValue(out, "+COPS:")
		parts := strings.Split(v, ",")
		if len(parts) >= 3 {
			st.Operator = strings.Trim(strings.TrimSpace(parts[2]), "\"")
		}
		if len(parts) >= 4 {
			act, _ := strconv.Atoi(strings.TrimSpace(parts[3]))
			switch act {
			case 0, 1, 3:
				st.NetType = "2G GSM"
			case 2, 4, 5, 6:
				st.NetType = "3G WCDMA/HSPA"
			case 7:
				st.NetType = "4G LTE"
			case 11, 12, 13:
				st.NetType = "5G NR"
			default:
				st.NetType = fmt.Sprintf("Di động (AcT %d)", act)
			}
		}
	}

	// Signal strength (AT+CSQ)
	if out, err := sendAT(port, "AT+CSQ", 800); err == nil {
		v := cleanATValue(out, "+CSQ:")
		parts := strings.Split(v, ",")
		if len(parts) >= 1 {
			csq, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err == nil {
				st.CSQ = csq
				st.RSSI, st.SignalBars, st.SignalPercent = parseSignalFromCSQ(csq)
			}
		}
	}

	// Detailed 4G/5G cell info: Quectel -> Sierra/Dell -> Universal 3GPP AT+CESQ
	if out, err := sendAT(port, `AT+QENG="servingcell"`, 1000); err == nil && strings.Contains(out, "+QENG:") {
		for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "+QENG:") {
				continue
			}
			f := strings.Split(line, ",")
			for i := range f {
				f[i] = strings.Trim(strings.TrimSpace(f[i]), "\"")
			}
			if strings.Contains(line, "\"NR5G-NSA\"") {
				st.NetType = "5G NSA"
				if len(f) >= 9 {
					st.RSRP = f[4] + " dBm"
					st.SINR = f[5] + " dB"
					st.RSRQ = f[6] + " dB"
					st.Band = "n" + f[8]
				}
			} else if strings.Contains(line, "\"NR5G-SA\"") {
				st.NetType = "5G SA"
				if len(f) >= 15 {
					st.CellID = f[6]
					st.Band = "n" + f[10]
					st.RSRP = f[12] + " dBm"
					st.RSRQ = f[13] + " dB"
					st.SINR = f[14] + " dB"
				}
			} else if strings.Contains(line, "\"LTE\"") && len(f) >= 17 {
				if st.NetType == "" || st.NetType == "4G LTE" {
					st.NetType = "4G LTE"
				}
				st.CellID = f[6]
				st.Band = "B" + f[9]
				st.RSRP = f[13] + " dBm"
				st.RSRQ = f[14] + " dB"
				st.SINR = f[16] + " dB"
			}
		}
	} else if out, err := sendAT(port, "AT!GSTATUS?", 1000); err == nil && strings.Contains(out, "Temperature:") {
		// Sierra Wireless / Dell DW5811e / DW5821e
		for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
			l := strings.TrimSpace(line)
			if strings.Contains(l, "Temperature:") {
				if f := strings.Fields(l); len(f) >= 2 {
					st.TempC = f[1] + " °C"
				}
			} else if strings.Contains(l, "LTE band:") {
				if idx := strings.Index(l, "LTE band:"); idx >= 0 {
					f := strings.Fields(l[idx+9:])
					if len(f) > 0 {
						st.Band = f[0]
					}
				}
			} else if strings.Contains(l, "RSRP (dBm):") && st.RSRP == "" {
				if idx := strings.Index(l, "RSRP (dBm):"); idx >= 0 {
					f := strings.Fields(l[idx+11:])
					if len(f) > 0 {
						st.RSRP = f[0] + " dBm"
					}
				}
			} else if strings.Contains(l, "RSRQ (dB):") && st.RSRQ == "" {
				if idx := strings.Index(l, "RSRQ (dB):"); idx >= 0 {
					f := strings.Fields(l[idx+10:])
					if len(f) > 0 {
						st.RSRQ = f[0] + " dB"
					}
				}
			} else if strings.Contains(l, "SINR (dB):") && st.SINR == "" {
				if idx := strings.Index(l, "SINR (dB):"); idx >= 0 {
					f := strings.Fields(l[idx+10:])
					if len(f) > 0 {
						st.SINR = f[0] + " dB"
					}
				}
			}
		}
	}

	if st.RSRP == "" {
		if out, err := sendAT(port, "AT+CESQ", 800); err == nil && strings.Contains(out, "+CESQ:") {
			v := cleanATValue(out, "+CESQ:")
			f := strings.Split(v, ",")
			if len(f) >= 6 {
				rsrqIdx, _ := strconv.Atoi(strings.TrimSpace(f[4]))
				rsrpIdx, _ := strconv.Atoi(strings.TrimSpace(f[5]))
				if rsrpIdx >= 0 && rsrpIdx <= 97 {
					st.RSRP = fmt.Sprintf("%d dBm", -140+rsrpIdx)
				}
				if rsrqIdx >= 0 && rsrqIdx <= 34 {
					st.RSRQ = fmt.Sprintf("%.1f dB", -19.5+float64(rsrqIdx)*0.5)
				}
			}
		}
	}

	// Modem temperature (Quectel)
	if st.TempC == "" {
		if out, err := sendAT(port, "AT+QTEMP", 700); err == nil && strings.Contains(out, "+QTEMP:") {
			v := cleanATValue(out, "+QTEMP:")
			parts := strings.Split(v, ",")
			if len(parts) >= 2 {
				tVal := strings.Trim(strings.TrimSpace(parts[1]), "\"")
				if tVal != "" && tVal != "0" {
					st.TempC = tVal + " °C"
				}
			} else if len(parts) == 1 && parts[0] != "" {
				st.TempC = strings.Trim(parts[0], "\"") + " °C"
			}
		}
	}

	// Network clock (NITZ)
	if out, err := sendAT(port, "AT+CCLK?", 700); err == nil && strings.Contains(out, "+CCLK:") {
		st.ModemTime = strings.Trim(cleanATValue(out, "+CCLK:"), "\"")
	}

	return st
}

// =========================================================================
// FIX USB MODEM / WWAN (Dell DW5821e, Foxconn, Quectel, Sierra, Fibocom, SIMCom, Huawei, ZTE)
// =========================================================================

func isNativeWWANVendor(vid string) bool {
	switch strings.ToLower(strings.TrimSpace(vid)) {
	case "413c", "0489", "2c7c", "1199", "2cb7", "2dee", "1e0e", "1bc7", "305a", "8087", "0e8d":
		return true
	}
	return false
}

func readSysFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func fixUSBModem() (string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	var logs []string
	addLog := func(format string, args ...interface{}) {
		msg := fmt.Sprintf(format, args...)
		logs = append(logs, msg)
		logApp("FixUSB: %s", msg)
	}

	addLog("=== BẮT ĐẦU KHẮC PHỤC USB MODEM / CARD WWAN 4G-5G ===")

	// 1. Stop conflicting usb_modeswitch / zerocd / eject daemons
	_ = exec.Command("killall", "-q", "usb_modeswitch").Run()
	_ = exec.Command("killall", "-q", "zerocd").Run()
	_ = exec.Command("killall", "-q", "eject").Run()
	addLog("1. Đã dừng tiến trình usb-modeswitch / zerocd (tránh xung đột card DW5821e & M.2).")

	// 2. Ensure NVRAM modem settings are sane for modern 4G/5G WWAN
	_ = exec.Command("nvram", "set", "modem_rule=1").Run()
	_ = exec.Command("nvram", "set", "modem_zcd=2").Run()
	if mt, _ := strconv.Atoi(runCmdOut("nvram", "get", "modem_type")); mt < 3 {
		_ = exec.Command("nvram", "set", "modem_type=3").Run()
	}
	_ = exec.Command("nvram", "commit").Run()
	addLog("2. Đã tắt ZeroCD (modem_zcd=2) và bật chế độ NDIS 4G/5G trong NVRAM.")

	// 3. Load all USB Serial & WWAN Network kernel modules
	mods := [][]string{
		{"usbserial"}, {"usb_wwan"}, {"cdc_wdm"}, {"usbnet"},
		{"cdc_ether"}, {"rndis_host"}, {"qmi_wwan"},
		{"cdc_ncm", "prefer_mbim=0"}, {"huawei_cdc_ncm"}, {"cdc_mbim"}, {"sierra_net"},
		{"cdc_acm"}, {"qcserial"}, {"sierra"}, {"option"},
	}
	for _, m := range mods {
		_ = exec.Command("modprobe", m...).Run()
	}
	addLog("3. Đã nạp đầy đủ driver kernel (option, qmi_wwan, cdc_ether, rndis_host, cdc_ncm, cdc_acm, cdc_mbim).")

	// 4. Scan /sys/bus/usb/devices for WWAN/Modem cards & fix stuck USB configuration / authorization
	entries, _ := filepath.Glob("/sys/bus/usb/devices/*")
	foundDevices := 0
	type usbDevInfo struct {
		dir     string
		vid     string
		pid     string
		product string
		cfgVal  string
		numCfg  string
	}
	var wwanDevs []usbDevInfo

	for _, d := range entries {
		base := filepath.Base(d)
		if strings.Contains(base, ":") || strings.HasPrefix(base, "usb") {
			continue
		}
		vid := strings.ToLower(readSysFile(filepath.Join(d, "idVendor")))
		pid := strings.ToLower(readSysFile(filepath.Join(d, "idProduct")))
		if vid == "" || pid == "" || vid == "1d6b" {
			continue
		}
		prod := readSysFile(filepath.Join(d, "product"))
		cfgVal := readSysFile(filepath.Join(d, "bConfigurationValue"))
		numCfg := readSysFile(filepath.Join(d, "bNumConfigurations"))
		foundDevices++
		addLog("   • Phát hiện USB [%s]: VID:PID=%s:%s (%s) [Cfg %s/%s]", base, vid, pid, prod, cfgVal, numCfg)
		if isNativeWWANVendor(vid) || vid == "12d1" || vid == "19d2" || vid == "05c6" || vid == "1410" {
			wwanDevs = append(wwanDevs, usbDevInfo{d, vid, pid, prod, cfgVal, numCfg})
		}
	}

	if foundDevices == 0 {
		addLog("⚠ Không thấy thiết bị USB nào gắn trên bus! Hãy kiểm tra nguồn cấp / khe cắm adapter M.2-USB.")
	}

	// 5. Fix USB configuration & dynamic driver binding for detected WWAN devices
	for _, dev := range wwanDevs {
		// If multi-config WWAN card (e.g. DW5821e / Sierra / Foxconn) was pushed to config #2 (MBIM) without QMI/AT, restore config #1!
		if isNativeWWANVendor(dev.vid) && dev.numCfg != "" && dev.numCfg != "1" && dev.cfgVal != "1" {
			addLog("4. Card %s:%s đang ở USB Config #%s -> Chuyển về Config #1 (QMI/AT)...", dev.vid, dev.pid, dev.cfgVal)
			_ = os.WriteFile(filepath.Join(dev.dir, "bConfigurationValue"), []byte("1\n"), 0644)
			time.Sleep(1200 * time.Millisecond)
		}

		// Dynamic bind into option & qmi_wwan in case an uncommon PID was not listed statically
		idPair := fmt.Sprintf("%s %s\n", dev.vid, dev.pid)
		_ = os.WriteFile("/sys/bus/usb-serial/drivers/option1/new_id", []byte(idPair), 0644)
		_ = os.WriteFile("/sys/bus/usb/drivers/qmi_wwan/new_id", []byte(idPair), 0644)
	}

	// If we have WWAN devices but still NO ttyUSB/ttyACM AND NO wwan/weth/usb netdev -> soft USB re-enumerate
	ports := listSerialPorts()
	netIfs := findUSBNetInterfaces()
	if len(wwanDevs) > 0 && len(ports) == 0 && len(netIfs) == 0 {
		addLog("4. Chưa thấy cổng AT hoặc giao diện mạng -> Thực hiện Reset mềm thiết bị USB...")
		for _, dev := range wwanDevs {
			authFile := filepath.Join(dev.dir, "authorized")
			_ = os.WriteFile(authFile, []byte("0\n"), 0644)
			time.Sleep(800 * time.Millisecond)
			_ = os.WriteFile(authFile, []byte("1\n"), 0644)
		}
		time.Sleep(2500 * time.Millisecond)
		ports = listSerialPorts()
		netIfs = findUSBNetInterfaces()
	}

	// 6. Probe AT port and wake radio (AT+CFUN=1) if card is in airplane / LPM mode
	cachedATPort = ""
	atPort, allPorts := detectATPortLocked("")
	if atPort != "" {
		addLog("5. Tìm thấy cổng AT: %s (tổng %d cổng: %s)", atPort, len(allPorts), strings.Join(allPorts, ", "))
		_, _ = sendAT(atPort, "ATE0", 600)
		if out, err := sendAT(atPort, "AT+CFUN?", 800); err == nil {
			if !strings.Contains(out, "+CFUN: 1") {
				addLog("   • Card đang tắt sóng (%s) -> Kích hoạt AT+CFUN=1...", cleanATValue(out, "+CFUN:"))
				_, _ = sendAT(atPort, "AT+CFUN=1", 2000)
				time.Sleep(1000 * time.Millisecond)
			}
		}
		// Trigger ECM/NCM data session for Quectel / Fibocom / Sierra if applicable
		apn := strings.TrimSpace(runCmdOut("nvram", "get", "modem_apn"))
		if apn != "" {
			_, _ = sendAT(atPort, fmt.Sprintf(`AT+CGDCONT=1,"IP","%s"`, apn), 1000)
		}
		cgmi := ""
		if out, err := sendAT(atPort, "AT+CGMI", 700); err == nil {
			cgmi = strings.ToUpper(out)
		}
		switch {
		case strings.Contains(cgmi, "QUECTEL"):
			_, _ = sendAT(atPort, "AT+QNETDEVCTL=1,1,1", 1200)
		case strings.Contains(cgmi, "FIBOCOM"):
			_, _ = sendAT(atPort, "AT+GTRNDIS=1,1", 1200)
		case strings.Contains(cgmi, "SIERRA"):
			_, _ = sendAT(atPort, "AT!SCACT=1,1", 1200)
		}
	} else {
		addLog("5. Chưa phát hiện cổng AT (nếu là USB HiLink/RNDIS thì vẫn vào mạng bình thường qua giao diện mạng).")
	}

	// 7. Configure QMI raw_ip if qmi_wwan netdev exists and ensure /tmp/modem/<ifname> marker exists for Padavan rc
	netIfs = findUSBNetInterfaces()
	if len(netIfs) > 0 {
		addLog("6. Giao diện mạng 4G/5G hiện có: %s", strings.Join(netIfs, ", "))
		_ = os.MkdirAll("/tmp/modem", 0777)
		for _, nif := range netIfs {
			marker := filepath.Join("/tmp/modem", nif)
			if _, err := os.Stat(marker); err != nil {
				_ = os.WriteFile(marker, []byte("pref=1\ndevnum=1\n"), 0644)
			}
			rawIPPath := fmt.Sprintf("/sys/class/net/%s/qmi/raw_ip", nif)
			if _, err := os.Stat(rawIPPath); err == nil {
				// Ensure modern QMI cards (DW5821e/Foxconn/Quectel/Sierra) use raw_ip=Y
				for _, dev := range wwanDevs {
					if isNativeWWANVendor(dev.vid) {
						_ = exec.Command("ifconfig", nif, "down").Run()
						_ = os.WriteFile(rawIPPath, []byte("Y\n"), 0644)
						_ = exec.Command("ifconfig", nif, "up").Run()
						addLog("   • Đã bật QMI raw_ip=Y cho %s (chuẩn Qualcomm SDX20/SDX55/DW5821e).", nif)
						break
					}
				}
			}
		}
	} else {
		addLog("6. Chưa thấy giao diện mạng wwan/weth/usb.")
	}

	addLog("7. Đang khởi động lại kết nối WAN 4G/5G (restart_wan)...")
	go func() {
		time.Sleep(600 * time.Millisecond)
		_ = exec.Command("restart_wan").Run()
	}()
	addLog("=== HOÀN TẤT FIX USB! Chờ 5-10 giây để modem nhận IP mạng. ===")

	return strings.Join(logs, "\n"), nil
}

func findUSBNetInterfaces() []string {
	var res []string
	entries, _ := os.ReadDir("/sys/class/net")
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "wwan") || strings.HasPrefix(name, "weth") || strings.HasPrefix(name, "usb") {
			res = append(res, name)
		}
	}
	sort.Strings(res)
	return res
}

// =========================================================================
// SMS PDU + UCS2 (Tiếng Việt) + Text-Mode Fallback + Multi-Storage Engine
// =========================================================================

type rawPDUEntry struct {
	Index   int
	Storage string
	Stat    int
	Sender  string
	TS      string
	Text    string
	Ref     int
	Total   int
	Seq     int
}

func swapSemiOctets(s string) string {
	b := []byte(s)
	for i := 0; i+1 < len(b); i += 2 {
		b[i], b[i+1] = b[i+1], b[i]
	}
	return strings.TrimRight(string(b), "Ff")
}

func decodeGSM7(data []byte, charCount int, fillBits int) string {
	var out []rune
	esc := false
	for i := 0; i < charCount; i++ {
		bitPos := i*7 + fillBits
		byteIdx := bitPos / 8
		bitOff := uint(bitPos % 8)
		if byteIdx >= len(data) {
			break
		}
		val := data[byteIdx] >> bitOff
		if bitOff > 1 && byteIdx+1 < len(data) {
			val |= data[byteIdx+1] << (8 - bitOff)
		}
		val &= 0x7f
		if esc {
			esc = false
			if r, ok := gsm7ExtMap[val]; ok {
				out = append(out, r)
			} else {
				out = append(out, ' ')
			}
			continue
		}
		if val == 0x1b {
			esc = true
			continue
		}
		if int(val) < len(gsm7DefaultTbl) {
			out = append(out, gsm7DefaultTbl[val])
		} else {
			out = append(out, rune(val))
		}
	}
	return string(out)
}

func decodeUCS2(data []byte) string {
	n := len(data) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
	}
	return string(utf16.Decode(u16))
}

func decodeUCS2HexIfPossible(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "\""))
	if len(s) >= 4 && len(s)%4 == 0 && reHexLine.MatchString(s) {
		if b, err := hex.DecodeString(s); err == nil {
			return decodeUCS2(b)
		}
	}
	if len(s) >= 4 && len(s)%4 == 0 {
		allHex := true
		for i := 0; i < len(s); i++ {
			c := s[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				allHex = false
				break
			}
		}
		if allHex {
			if b, err := hex.DecodeString(s); err == nil {
				return decodeUCS2(b)
			}
		}
	}
	return s
}

func decodeSMSPDU(index int, storage string, stat int, hexStr string) (rawPDUEntry, error) {
	entry := rawPDUEntry{Index: index, Storage: storage, Stat: stat, Total: 1, Seq: 1}
	hexStr = strings.TrimSpace(hexStr)
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) < 10 {
		return entry, fmt.Errorf("pdu hex lỗi")
	}
	pos := 0
	smscLen := int(b[pos])
	pos += 1 + smscLen
	if pos >= len(b) {
		return entry, fmt.Errorf("pdu ngắn")
	}
	pduType := b[pos]
	pos++
	mti := pduType & 0x03
	hasUDH := (pduType & 0x40) != 0

	// Skip SMS-SUBMIT (mti == 1) message reference byte if stored in MT/ME sent box
	isSubmit := (mti == 1)
	if isSubmit {
		if pos >= len(b) {
			return entry, fmt.Errorf("pdu submit ngắn")
		}
		pos++ // TP-MR
	}

	// Originating (DELIVER) or Destination (SUBMIT) address
	if pos+1 >= len(b) {
		return entry, fmt.Errorf("thiếu địa chỉ")
	}
	oaLen := int(b[pos]) // number of semi-octets (digits)
	pos++
	oaType := b[pos]
	pos++
	oaBytes := (oaLen + 1) / 2
	if pos+oaBytes > len(b) {
		return entry, fmt.Errorf("địa chỉ ngắn")
	}
	oaRaw := b[pos : pos+oaBytes]
	pos += oaBytes

	if (oaType & 0x70) == 0x50 {
		// Alphanumeric sender (e.g., VIETTEL, MOBIFONE, TPBank, VPBANK)
		charCnt := (oaLen * 4) / 7
		entry.Sender = strings.TrimRight(decodeGSM7(oaRaw, charCnt, 0), "\x00@")
	} else {
		num := swapSemiOctets(strings.ToUpper(hex.EncodeToString(oaRaw)))
		if (oaType & 0x70) == 0x10 {
			num = "+" + num
		}
		entry.Sender = num
	}
	if isSubmit {
		entry.Sender = "Đã gửi -> " + entry.Sender
	}

	if pos+2 >= len(b) {
		return entry, fmt.Errorf("thiếu PID/DCS")
	}
	_ = b[pos] // PID
	pos++
	dcs := b[pos]
	pos++

	if isSubmit {
		vpf := (pduType >> 3) & 0x03
		if vpf == 2 {
			pos++
		} else if vpf == 1 || vpf == 3 {
			pos += 7
		}
	} else {
		if pos+7 > len(b) {
			return entry, fmt.Errorf("thiếu SCTS")
		}
		tsHex := swapSemiOctets(strings.ToUpper(hex.EncodeToString(b[pos : pos+7])))
		pos += 7
		if len(tsHex) >= 12 {
			entry.TS = fmt.Sprintf("%s/%s/20%s %s:%s:%s", tsHex[4:6], tsHex[2:4], tsHex[0:2], tsHex[6:8], tsHex[8:10], tsHex[10:12])
		}
	}

	if pos >= len(b) {
		return entry, nil
	}
	udl := int(b[pos])
	pos++
	ud := b[pos:]

	udhBytes := 0
	if hasUDH && len(ud) > 0 {
		udhl := int(ud[0])
		if 1+udhl <= len(ud) {
			udhBytes = 1 + udhl
			i := 1
			for i+1 < udhBytes {
				iei := ud[i]
				ielen := int(ud[i+1])
				if i+2+ielen > udhBytes {
					break
				}
				if iei == 0x00 && ielen == 3 {
					entry.Ref = int(ud[i+2])
					entry.Total = int(ud[i+3])
					entry.Seq = int(ud[i+4])
				} else if iei == 0x08 && ielen == 4 {
					entry.Ref = int(ud[i+2])<<8 | int(ud[i+3])
					entry.Total = int(ud[i+4])
					entry.Seq = int(ud[i+5])
				}
				i += 2 + ielen
			}
		}
	}

	coding := (dcs >> 2) & 0x03
	switch coding {
	case 2: // UCS2 UTF-16BE (Tiếng Việt có dấu!)
		if udhBytes <= len(ud) {
			entry.Text = decodeUCS2(ud[udhBytes:])
		}
	case 1: // 8-bit data
		if udhBytes <= len(ud) {
			entry.Text = string(ud[udhBytes:])
		}
	default: // GSM 7-bit
		fillBits := 0
		skipSeptets := 0
		if udhBytes > 0 {
			totalBits := udhBytes * 8
			skipSeptets = (totalBits + 6) / 7
			fillBits = skipSeptets*7 - totalBits
			if udhBytes <= len(ud) {
				ud = ud[udhBytes:]
			}
		}
		chars := udl - skipSeptets
		if chars < 0 {
			chars = 0
		}
		entry.Text = decodeGSM7(ud, chars, fillBits)
	}
	return entry, nil
}

func detectAvailableSMSStorages(port string) []string {
	out, err := sendAT(port, "AT+CPMS=?", 1000)
	if err != nil {
		return []string{"ME", "SM"}
	}
	upper := strings.ToUpper(out)
	var list []string
	// Prefer ME and SM separately so we know exact storage for delete; use MT only if neither ME nor SM is listed
	if strings.Contains(upper, `"ME"`) {
		list = append(list, "ME")
	}
	if strings.Contains(upper, `"SM"`) {
		list = append(list, "SM")
	}
	if len(list) == 0 && strings.Contains(upper, `"MT"`) {
		list = append(list, "MT")
	}
	if len(list) == 0 {
		list = []string{"SM", "ME"}
	}
	return list
}

func readSMSFromStoragePDU(port, storage string) ([]rawPDUEntry, bool) {
	if out, err := sendAT(port, fmt.Sprintf(`AT+CPMS="%s"`, storage), 1000); err != nil || strings.Contains(out, "ERROR") {
		return nil, false
	}
	if out, err := sendAT(port, "AT+CMGF=0", 800); err != nil || strings.Contains(out, "ERROR") {
		return nil, false
	}
	out, err := sendAT(port, "AT+CMGL=4", 4500)
	if err != nil || strings.Contains(out, "ERROR") {
		return nil, false
	}

	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	var rawEntries []rawPDUEntry
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "+CMGL:") {
			continue
		}
		meta := strings.TrimSpace(strings.TrimPrefix(l, "+CMGL:"))
		parts := strings.Split(meta, ",")
		if len(parts) < 2 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		stat, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
		// Skip any URC lines inserted between +CMGL header and hex PDU line
		for j := i + 1; j < len(lines); j++ {
			pduLine := strings.TrimSpace(lines[j])
			if pduLine == "" || isURCLine(pduLine) {
				continue
			}
			if pduLine == "OK" || strings.HasPrefix(pduLine, "+CMGL:") {
				break
			}
			if reHexLine.MatchString(pduLine) && len(pduLine)%2 == 0 {
				if e, derr := decodeSMSPDU(idx, storage, stat, pduLine); derr == nil {
					rawEntries = append(rawEntries, e)
				}
				i = j
			}
			break
		}
	}
	return rawEntries, true
}

func readSMSFromStorageTextFallback(port, storage string) []SMSMessage {
	if out, err := sendAT(port, fmt.Sprintf(`AT+CPMS="%s"`, storage), 1000); err != nil || strings.Contains(out, "ERROR") {
		return nil
	}
	_, _ = sendAT(port, "AT+CMGF=1", 800)
	out, err := sendAT(port, `AT+CMGL="ALL"`, 4500)
	if err != nil || strings.Contains(out, "ERROR") {
		return nil
	}

	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	var msgs []SMSMessage
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "+CMGL:") {
			continue
		}
		meta := strings.TrimSpace(strings.TrimPrefix(l, "+CMGL:"))
		parts := strings.Split(meta, ",")
		if len(parts) < 3 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		statStr := strings.ToUpper(strings.Trim(strings.TrimSpace(parts[1]), "\""))
		sender := decodeUCS2HexIfPossible(parts[2])
		ts := ""
		if len(parts) >= 5 {
			ts = strings.Trim(strings.Join(parts[4:], ","), "\" ")
		}
		var bodyLines []string
		for j := i + 1; j < len(lines); j++ {
			bl := strings.TrimSpace(lines[j])
			if bl == "OK" || strings.HasPrefix(bl, "+CMGL:") {
				i = j - 1
				break
			}
			if isURCLine(bl) {
				continue
			}
			bodyLines = append(bodyLines, bl)
			if j == len(lines)-1 {
				i = j
			}
		}
		body := decodeUCS2HexIfPossible(strings.Join(bodyLines, "\n"))
		msgs = append(msgs, SMSMessage{
			Indices:   []int{idx},
			Index:     idx,
			Storage:   storage,
			Sender:    sender,
			Timestamp: ts,
			Text:      body,
			Unread:    strings.Contains(statStr, "UNREAD"),
		})
	}
	return msgs
}

func listSMS(portOverride string) ([]SMSMessage, string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return nil, "", fmt.Errorf("chưa tìm thấy modem 4G/5G (hãy bấm Fix USB)")
	}

	_, _ = sendAT(port, "ATE0", 600)
	storages := detectAvailableSMSStorages(port)

	var allRaw []rawPDUEntry
	var fallbackMsgs []SMSMessage
	pduWorked := false

	for _, stg := range storages {
		if entries, ok := readSMSFromStoragePDU(port, stg); ok {
			pduWorked = true
			allRaw = append(allRaw, entries...)
		} else {
			fallbackMsgs = append(fallbackMsgs, readSMSFromStorageTextFallback(port, stg)...)
		}
	}

	// Merge multipart concatenated SMS per storage
	type mpKey struct {
		storage string
		sender  string
		ref     int
		total   int
	}
	groups := map[mpKey][]rawPDUEntry{}
	var singles []SMSMessage

	for _, e := range allRaw {
		if e.Total > 1 {
			k := mpKey{storage: e.Storage, sender: e.Sender, ref: e.Ref, total: e.Total}
			groups[k] = append(groups[k], e)
		} else {
			singles = append(singles, SMSMessage{
				Indices:   []int{e.Index},
				Index:     e.Index,
				Storage:   e.Storage,
				Sender:    e.Sender,
				Timestamp: e.TS,
				Text:      e.Text,
				Unread:    e.Stat == 0,
			})
		}
	}

	for _, grp := range groups {
		sort.Slice(grp, func(i, j int) bool { return grp[i].Seq < grp[j].Seq })
		var sb strings.Builder
		var idxs []int
		unread := false
		for _, p := range grp {
			sb.WriteString(p.Text)
			idxs = append(idxs, p.Index)
			if p.Stat == 0 {
				unread = true
			}
		}
		singles = append(singles, SMSMessage{
			Indices:   idxs,
			Index:     idxs[0],
			Storage:   grp[0].Storage,
			Sender:    grp[0].Sender,
			Timestamp: grp[0].TS,
			Text:      sb.String(),
			Unread:    unread,
		})
	}

	singles = append(singles, fallbackMsgs...)

	// Deduplicate in case a modem aliases ME and SM to the same physical store
	dedup := make([]SMSMessage, 0, len(singles))
	seen := map[string]bool{}
	for _, m := range singles {
		dk := fmt.Sprintf("%s|%s|%s", m.Sender, m.Timestamp, m.Text)
		if seen[dk] {
			continue
		}
		seen[dk] = true
		dedup = append(dedup, m)
	}

	if !pduWorked && len(dedup) == 0 {
		// Try reading current default storage without AT+CPMS switch (some simple USB dongles)
		if out, err := sendAT(port, "AT+CMGF=0", 800); err == nil && !strings.Contains(out, "ERROR") {
			if out2, err2 := sendAT(port, "AT+CMGL=4", 4000); err2 == nil {
				lines := strings.Split(strings.ReplaceAll(out2, "\r", ""), "\n")
				for i := 0; i < len(lines); i++ {
					l := strings.TrimSpace(lines[i])
					if strings.HasPrefix(l, "+CMGL:") && i+1 < len(lines) {
						parts := strings.Split(strings.TrimSpace(strings.TrimPrefix(l, "+CMGL:")), ",")
						if len(parts) >= 2 {
							idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
							stat, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
							pduLine := strings.TrimSpace(lines[i+1])
							if reHexLine.MatchString(pduLine) {
								if e, derr := decodeSMSPDU(idx, "", stat, pduLine); derr == nil {
									dedup = append(dedup, SMSMessage{
										Indices:   []int{e.Index},
										Index:     e.Index,
										Sender:    e.Sender,
										Timestamp: e.TS,
										Text:      e.Text,
										Unread:    e.Stat == 0,
									})
								}
							}
						}
					}
				}
			}
		}
	}

	sort.Slice(dedup, func(i, j int) bool {
		if dedup[i].Timestamp != dedup[j].Timestamp {
			return dedup[i].Timestamp > dedup[j].Timestamp
		}
		return dedup[i].Index > dedup[j].Index
	})
	return dedup, port, nil
}

// buildSubmitPDU constructs a 3GPP SMS-SUBMIT PDU supporting both pure ASCII/GSM-7 and Vietnamese UCS2!
func buildSubmitPDU(number, text string) (pduHex string, tpduLen int, err error) {
	num := strings.TrimSpace(number)
	toa := byte(0x81) // National/unknown
	if strings.HasPrefix(num, "+") {
		toa = 0x91 // International
		num = num[1:]
	}
	var digits []byte
	for i := 0; i < len(num); i++ {
		if num[i] >= '0' && num[i] <= '9' {
			digits = append(digits, num[i])
		}
	}
	if len(digits) == 0 {
		return "", 0, fmt.Errorf("số điện thoại nhận không hợp lệ")
	}
	daLen := byte(len(digits))
	if len(digits)%2 == 1 {
		digits = append(digits, 'F')
	}
	swapped := swapSemiOctets(string(digits))
	daBytes, err := hex.DecodeString(swapped)
	if err != nil {
		return "", 0, err
	}

	// Check if text fits in pure 7-bit ASCII (<=160 chars) or requires UCS2 (Vietnamese / Unicode)
	isASCII := true
	for _, r := range text {
		if r < 0x20 || r > 0x7E {
			isASCII = false
			break
		}
	}

	var tpdu []byte
	tpdu = append(tpdu, 0x01) // SMS-SUBMIT, no VP, no UDH
	tpdu = append(tpdu, 0x00) // TP-MR = 0
	tpdu = append(tpdu, daLen, toa)
	tpdu = append(tpdu, daBytes...)
	tpdu = append(tpdu, 0x00) // TP-PID = 0

	if isASCII && len(text) <= 160 {
		tpdu = append(tpdu, 0x00) // DCS = 7-bit default alphabet
		septets := make([]byte, 0, len(text))
		for _, r := range text {
			idx := byte('?')
			for ti, tr := range gsm7DefaultTbl {
				if tr == r {
					idx = byte(ti)
					break
				}
			}
			septets = append(septets, idx)
		}
		tpdu = append(tpdu, byte(len(septets)))
		// Pack 7-bit septets into octets
		var packed []byte
		var carry byte
		var carryBits uint
		for _, s := range septets {
			if carryBits == 0 {
				carry = s & 0x7F
				carryBits = 7
			} else {
				packed = append(packed, carry|(s<<carryBits))
				carry = s >> (8 - carryBits)
				carryBits--
			}
		}
		if carryBits > 0 {
			packed = append(packed, carry)
		}
		tpdu = append(tpdu, packed...)
	} else {
		// UCS2 (UTF-16BE) — supports full Vietnamese accents!
		u16 := utf16.Encode([]rune(text))
		if len(u16) > 70 {
			u16 = u16[:70]
		}
		tpdu = append(tpdu, 0x08) // DCS = UCS2
		tpdu = append(tpdu, byte(len(u16)*2))
		for _, v := range u16 {
			tpdu = append(tpdu, byte(v>>8), byte(v&0xFF))
		}
	}

	// Prepend SMSC length 0x00 (use default SMSC stored on SIM)
	full := append([]byte{0x00}, tpdu...)
	return strings.ToUpper(hex.EncodeToString(full)), len(tpdu), nil
}

func sendSMS(portOverride, number, text string) error {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}
	number = strings.TrimSpace(number)
	text = strings.TrimSpace(text)
	if number == "" || text == "" {
		return fmt.Errorf("vui lòng nhập số nhận và nội dung tin nhắn")
	}

	_, _ = sendAT(port, "ATE0", 600)

	// Strategy 1: Universal PDU Mode (supports Vietnamese UTF-16 & ASCII on ALL cards: DW5821e, Quectel, Sierra, Fibocom, Huawei, ZTE, SIMCom)
	if pduHex, tpduLen, perr := buildSubmitPDU(number, text); perr == nil {
		if out, err := sendAT(port, "AT+CMGF=0", 800); err == nil && !strings.Contains(out, "ERROR") {
			if _, serr := sendATTwoStage(port, fmt.Sprintf("AT+CMGS=%d", tpduLen), pduHex, 2500, 10000); serr == nil {
				logApp("Đã gửi SMS (PDU) tới %s qua %s", number, port)
				return nil
			}
		}
	}

	// Strategy 2: Fallback Text Mode (keeps single open fd across AT+CMGS and payload+\x1a!)
	_, _ = sendAT(port, "AT+CMGF=1", 800)
	_, _ = sendAT(port, `AT+CSCS="GSM"`, 800)
	if _, err := sendATTwoStage(port, fmt.Sprintf(`AT+CMGS="%s"`, number), text, 2500, 10000); err != nil {
		// Try IRA charset as final fallback
		_, _ = sendAT(port, `AT+CSCS="IRA"`, 800)
		if _, err2 := sendATTwoStage(port, fmt.Sprintf(`AT+CMGS="%s"`, number), text, 2500, 10000); err2 != nil {
			return fmt.Errorf("gửi SMS thất bại: %v", err2)
		}
	}
	logApp("Đã gửi SMS (Text) tới %s qua %s", number, port)
	_, _ = sendAT(port, "AT+CMGF=0", 600)
	return nil
}

func deleteSMS(portOverride string, storage string, indices []int, deleteAll bool) error {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}
	if deleteAll {
		for _, stg := range detectAvailableSMSStorages(port) {
			if out, err := sendAT(port, fmt.Sprintf(`AT+CPMS="%s","%s"`, stg, stg), 1000); err == nil && !strings.Contains(out, "ERROR") {
				if out2, err2 := sendAT(port, "AT+CMGD=1,4", 3500); err2 != nil || strings.Contains(out2, "ERROR") {
					// Fallback for modems that don't support delflag=4
					for i := 0; i < 50; i++ {
						_, _ = sendAT(port, fmt.Sprintf("AT+CMGD=%d", i), 400)
					}
				}
			}
		}
		return nil
	}
	if storage != "" {
		_, _ = sendAT(port, fmt.Sprintf(`AT+CPMS="%s","%s"`, storage, storage), 1000)
	}
	for _, idx := range indices {
		_, _ = sendAT(port, fmt.Sprintf("AT+CMGD=%d", idx), 1500)
	}
	return nil
}

// fixSMS diagnoses and normalizes SMS settings across ALL cellular cards
// (Dell DW5821e/T77W968, Quectel, Sierra, Fibocom, SIMCom, Huawei, ZTE, Telit).
func fixSMS(portOverride string) (string, string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	var logs []string
	addLog := func(format string, args ...interface{}) {
		msg := fmt.Sprintf(format, args...)
		logs = append(logs, msg)
		logApp("FixSMS: %s", msg)
	}

	addLog("=== BẮT ĐẦU CHUẨN HÓA & FIX SMS CHO CARD 4G/5G ===")

	// Force fresh AT port scan to pick the real SMS-capable AT port
	cachedATPort = ""
	port, ports := detectATPortLocked(portOverride)
	if port == "" {
		return "", "", fmt.Errorf("không tìm thấy cổng AT của modem 4G/5G (hãy bấm Fix USB trước!)")
	}
	addLog("1. Đã chọn cổng AT hỗ trợ SMS: %s (tổng %d cổng: %s)", port, len(ports), strings.Join(ports, ", "))

	_, _ = sendAT(port, "ATE0", 600)
	_, _ = sendAT(port, "AT+CMEE=2", 600)

	// Check SIM & Radio state
	if out, err := sendAT(port, "AT+CPIN?", 800); err == nil {
		addLog("2. Trạng thái SIM: %s", cleanATValue(out, "+CPIN:"))
	}
	if out, err := sendAT(port, "AT+CFUN?", 800); err == nil {
		if !strings.Contains(out, "+CFUN: 1") {
			_, _ = sendAT(port, "AT+CFUN=1", 1500)
			addLog("   • Đã kích hoạt radio AT+CFUN=1.")
		}
	}

	// Check SMSC service center
	if out, err := sendAT(port, "AT+CSCA?", 1000); err == nil && strings.Contains(out, "+CSCA:") {
		addLog("3. Trung tâm tin nhắn SMSC: %s", cleanATValue(out, "+CSCA:"))
	} else {
		addLog("3. Cảnh báo: Chưa đọc được số trung tâm SMSC từ SIM (vẫn có thể nhận SMS bình thường).")
	}

	// Inspect & normalize preferred SMS storage (critical for DW5821e, Sierra, Fibocom, Quectel!)
	storages := detectAvailableSMSStorages(port)
	addLog("4. Bộ nhớ SMS khả dụng: %s", strings.Join(storages, ", "))
	prefStg := "ME"
	hasME := false
	for _, s := range storages {
		if s == "ME" {
			hasME = true
			break
		}
	}
	if !hasME && len(storages) > 0 {
		prefStg = storages[0]
	}
	if out, err := sendAT(port, fmt.Sprintf(`AT+CPMS="%s","%s","%s"`, prefStg, prefStg, prefStg), 1200); err == nil && !strings.Contains(out, "ERROR") {
		addLog("   • Đã cấu hình bộ nhớ nhận/lưu SMS chuẩn -> %s (%s)", prefStg, cleanATValue(out, "+CPMS:"))
	} else if out, err := sendAT(port, `AT+CPMS="SM","SM","SM"`, 1200); err == nil && !strings.Contains(out, "ERROR") {
		addLog("   • Đã cấu hình bộ nhớ nhận/lưu SMS -> SM (%s)", cleanATValue(out, "+CPMS:"))
	}

	// Configure CNMI so incoming SMS are saved to storage instead of being discarded as raw URC
	cnmiOK := false
	for _, cnmi := range []string{"AT+CNMI=2,1,0,0,0", "AT+CNMI=1,1,0,0,0", "AT+CNMI=2,1"} {
		if out, err := sendAT(port, cnmi, 900); err == nil && strings.Contains(out, "OK") {
			addLog("5. Đã bật lưu SMS đến tự động (%s).", cnmi)
			cnmiOK = true
			break
		}
	}
	if !cnmiOK {
		addLog("5. Modem giữ cấu hình CNMI mặc định.")
	}

	// Enable PDU mode + UCS2 charset support
	if out, err := sendAT(port, "AT+CMGF=0", 800); err == nil && strings.Contains(out, "OK") {
		addLog("6. Đã đặt chế độ PDU (AT+CMGF=0) hỗ trợ đầy đủ Tiếng Việt có dấu & tin nhắn dài.")
	} else {
		_, _ = sendAT(port, "AT+CMGF=1", 800)
		addLog("6. Modem chỉ hỗ trợ Text Mode (AT+CMGF=1) -> đã bật chế độ tương thích.")
	}

	// Check current message count across all storages
	for _, stg := range storages {
		if out, err := sendAT(port, fmt.Sprintf(`AT+CPMS="%s"`, stg), 900); err == nil && strings.Contains(out, "+CPMS:") {
			addLog("   • Kiểm tra bộ nhớ %s: %s", stg, cleanATValue(out, "+CPMS:"))
		}
	}

	addLog("=== HOÀN TẤT FIX SMS! Đang tải lại hộp thư đến... ===")
	return strings.Join(logs, "\n"), port, nil
}

func runCustomAT(portOverride, cmd string) (string, string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return "", "", fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}
	cmd = strings.TrimSpace(cmd)
	if !strings.HasPrefix(strings.ToUpper(cmd), "AT") {
		return "", port, fmt.Errorf("lệnh AT phải bắt đầu bằng AT")
	}
	out, err := sendAT(port, cmd, 3000)
	return out, port, err
}

// =========================================================================
// Live Network Bandwidth Stats (/proc/net/dev)
// =========================================================================

func readNetworkTraffic() ([]IfaceStat, int64) {
	nowMs := time.Now().UnixMilli()
	wanIf := runCmdOut("nvram", "get", "wan0_ifname_t")

	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, nowMs
	}
	defer f.Close()

	var list []IfaceStat
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		if lineNo <= 2 {
			continue
		}
		line := strings.TrimSpace(sc.Text())
		colon := strings.Index(line, ":")
		if colon < 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 10 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)

		label := ""
		switch {
		case name == wanIf && wanIf != "":
			label = "WAN chính (" + name + ")"
		case strings.HasPrefix(name, "wwan") || strings.HasPrefix(name, "weth") || strings.HasPrefix(name, "usb") || strings.HasPrefix(name, "ppp"):
			label = "4G/5G USB (" + name + ")"
		case name == "eth3" || name == "eth4":
			label = "Cổng WAN (" + name + ")"
		case name == "br0":
			label = "Mạng LAN (br0)"
		case name == "ra0":
			label = "Wi-Fi 2.4G (ra0)"
		case name == "rai0":
			label = "Wi-Fi 5G (rai0)"
		case name == "tun0" || name == "wg0":
			label = "VPN (" + name + ")"
		default:
			continue
		}

		list = append(list, IfaceStat{
			Name:    name,
			Label:   label,
			RxBytes: rx,
			TxBytes: tx,
			Up:      rx > 0 || tx > 0,
		})
	}
	return list, nowMs
}
