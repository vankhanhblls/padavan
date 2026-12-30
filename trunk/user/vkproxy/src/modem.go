package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

	// Drain any stale buffer quickly
	doneCh := make(chan string, 1)
	errCh := make(chan error, 1)

	if _, err := f.WriteString(cmd + "\r\n"); err != nil {
		return "", err
	}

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
					strings.Contains(cur, "ERROR") ||
					strings.Contains(cur, "> ") {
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
		_ = f.Close()
		return "", fmt.Errorf("hết thời gian chờ phản hồi từ %s", port)
	}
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
	// Prefer typical AT ports (ttyUSB2, ttyUSB1, ttyUSB3, ttyACM0, ttyUSB0)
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
			default:
				return 10
			}
		}
		return score(order[i]) < score(order[j])
	})
	for _, p := range order {
		if out, err := sendAT(p, "AT", 700); err == nil && strings.Contains(out, "OK") {
			cachedATPort = p
			return p, ports
		}
	}
	return "", ports
}

func cleanATValue(out, cmdPrefix string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || l == "OK" || l == "ERROR" || strings.HasPrefix(l, "AT") {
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
		st.Error = "Chưa phát hiện card/USB 4G-5G có cổng AT (hãy kiểm tra đã cắm USB 4G/5G chưa)"
		return st
	}
	st.Connected = true

	if out, err := sendAT(port, "AT+CGMI", 800); err == nil {
		st.Manufacturer = strings.TrimPrefix(cleanATValue(out, ""), "+CGMI:")
		st.Manufacturer = strings.TrimSpace(st.Manufacturer)
	}
	if out, err := sendAT(port, "AT+CGMM", 800); err == nil {
		st.Model = strings.TrimPrefix(cleanATValue(out, ""), "+CGMM:")
		st.Model = strings.TrimSpace(st.Model)
	}
	if out, err := sendAT(port, "AT+CGSN", 800); err == nil {
		st.IMEI = strings.TrimPrefix(cleanATValue(out, ""), "+CGSN:")
		st.IMEI = strings.TrimSpace(st.IMEI)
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

	// Detailed 4G/5G cell info (Quectel AT+QENG="servingcell")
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
	} else if out, err := sendAT(port, "AT+CESQ", 800); err == nil && strings.Contains(out, "+CESQ:") {
		// Standard 3GPP 4G/5G extended signal quality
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

	// Modem temperature (Quectel)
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

	// Network clock (NITZ)
	if out, err := sendAT(port, "AT+CCLK?", 700); err == nil && strings.Contains(out, "+CCLK:") {
		st.ModemTime = strings.Trim(cleanATValue(out, "+CCLK:"), "\"")
	}

	return st
}

// =========================================================================
// SMS PDU + UCS2 (Tiếng Việt) + Multipart Decoder
// =========================================================================

type rawPDUEntry struct {
	Index  int
	Stat   int
	Sender string
	TS     string
	Text   string
	Ref    int
	Total  int
	Seq    int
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
	for i := 0; i < charCount; i++ {
		bitPos := i*7 + fillBits
		byteIdx := bitPos / 8
		bitOff := uint(bitPos % 8)
		if byteIdx >= len(data) {
			break
		}
		var val byte
		val = data[byteIdx] >> bitOff
		if bitOff > 1 && byteIdx+1 < len(data) {
			val |= data[byteIdx+1] << (8 - bitOff)
		}
		val &= 0x7f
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

func decodeSMSPDU(index, stat int, hexStr string) (rawPDUEntry, error) {
	entry := rawPDUEntry{Index: index, Stat: stat, Total: 1, Seq: 1}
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
	hasUDH := (pduType & 0x40) != 0

	// Originating address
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
		// Alphanumeric sender (e.g., VIETTEL, MOBIFONE, TPBank)
		charCnt := (oaLen * 4) / 7
		entry.Sender = strings.TrimRight(decodeGSM7(oaRaw, charCnt, 0), "\x00@")
	} else {
		num := swapSemiOctets(strings.ToUpper(hex.EncodeToString(oaRaw)))
		if (oaType & 0x70) == 0x10 {
			num = "+" + num
		}
		entry.Sender = num
	}

	if pos+9 >= len(b) {
		return entry, fmt.Errorf("thiếu PID/DCS/SCTS")
	}
	_ = b[pos] // PID
	pos++
	dcs := b[pos]
	pos++

	// Timestamp 7 bytes (YY MM DD HH MM SS TZ)
	tsHex := swapSemiOctets(strings.ToUpper(hex.EncodeToString(b[pos : pos+7])))
	pos += 7
	if len(tsHex) >= 12 {
		entry.TS = fmt.Sprintf("%s/%s/20%s %s:%s:%s", tsHex[4:6], tsHex[2:4], tsHex[0:2], tsHex[6:8], tsHex[8:10], tsHex[10:12])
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
			// Parse IEIs for concatenated SMS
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

func listSMS(portOverride string) ([]SMSMessage, string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return nil, "", fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}

	// Ensure PDU mode
	_, _ = sendAT(port, "AT+CMGF=0", 800)
	out, err := sendAT(port, "AT+CMGL=4", 4000)
	if err != nil {
		return nil, port, err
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
		if i+1 < len(lines) {
			pduLine := strings.TrimSpace(lines[i+1])
			if pduLine != "" && pduLine != "OK" {
				if e, derr := decodeSMSPDU(idx, stat, pduLine); derr == nil {
					rawEntries = append(rawEntries, e)
				}
				i++
			}
		}
	}

	// Merge multipart concatenated SMS
	type mpKey struct {
		sender string
		ref    int
		total  int
	}
	groups := map[mpKey][]rawPDUEntry{}
	var singles []SMSMessage

	for _, e := range rawEntries {
		if e.Total > 1 {
			k := mpKey{sender: e.Sender, ref: e.Ref, total: e.Total}
			groups[k] = append(groups[k], e)
		} else {
			singles = append(singles, SMSMessage{
				Indices:   []int{e.Index},
				Index:     e.Index,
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
			Sender:    grp[0].Sender,
			Timestamp: grp[0].TS,
			Text:      sb.String(),
			Unread:    unread,
		})
	}

	sort.Slice(singles, func(i, j int) bool { return singles[i].Index > singles[j].Index })
	return singles, port, nil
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

	_, _ = sendAT(port, "AT+CMGF=1", 800)
	_, _ = sendAT(port, `AT+CSCS="GSM"`, 800)
	out, err := sendAT(port, fmt.Sprintf(`AT+CMGS="%s"`, number), 2000)
	if err != nil || !strings.Contains(out, ">") {
		return fmt.Errorf("modem không sẵn sàng gửi SMS (%s)", strings.TrimSpace(out))
	}
	out2, err := sendAT(port, text+"\x1a", 8000)
	if err != nil || strings.Contains(out2, "ERROR") {
		return fmt.Errorf("gửi SMS thất bại: %s", strings.TrimSpace(out2))
	}
	logApp("Đã gửi SMS tới %s qua %s", number, port)
	return nil
}

func deleteSMS(portOverride string, indices []int, deleteAll bool) error {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked(portOverride)
	if port == "" {
		return fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}
	if deleteAll {
		_, err := sendAT(port, "AT+CMGD=1,4", 3000)
		return err
	}
	for _, idx := range indices {
		_, _ = sendAT(port, fmt.Sprintf("AT+CMGD=%d", idx), 1500)
	}
	return nil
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
		case strings.HasPrefix(name, "wwan") || strings.HasPrefix(name, "usb") || strings.HasPrefix(name, "ppp"):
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
