package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	timeSyncMu   sync.Mutex
	nitzInitDone = map[string]bool{}
	reModemClock = regexp.MustCompile(`"(\d{2,4})/(\d{2})/(\d{2}),(\d{2}):(\d{2}):(\d{2})([+-]\d{2})?`)
)

func setSystemClockUTC(utc time.Time) error {
	if utc.Year() < 2024 || utc.Year() > 2099 {
		return fmt.Errorf("thời gian không hợp lệ (%s)", utc.Format(time.RFC3339))
	}
	tv := syscall.NsecToTimeval(utc.UnixNano())
	if err := syscall.Settimeofday(&tv); err != nil {
		// Fallback to BusyBox date -u -s
		if err2 := exec.Command("date", "-u", "-s", utc.UTC().Format("2006-01-02 15:04:05")).Run(); err2 != nil {
			return fmt.Errorf("không đặt được giờ hệ thống: %v / %v", err, err2)
		}
	}
	_ = exec.Command("nvram", "set", "ntpc_counter=1").Run()
	syncLocalTimezone()
	return nil
}

// querySNTP fetches UTC time via UDP port 123 (RFC 4330) with strict short timeout.
func querySNTP(server string) (time.Time, error) {
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(server, "123"), 2*time.Second)
	if err != nil {
		return time.Time{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))

	req := make([]byte, 48)
	req[0] = 0x1B // LI=0, VN=3, Mode=3 (client)
	if _, err := conn.Write(req); err != nil {
		return time.Time{}, err
	}
	resp := make([]byte, 48)
	n, err := conn.Read(resp)
	if err != nil || n < 48 {
		return time.Time{}, fmt.Errorf("sntp short read")
	}
	secs := binary.BigEndian.Uint32(resp[40:44])
	if secs < 2208988800 {
		return time.Time{}, fmt.Errorf("sntp invalid timestamp")
	}
	unixSec := int64(secs) - 2208988800
	t := time.Unix(unixSec, 0).UTC()
	if t.Year() < 2024 || t.Year() > 2099 {
		return time.Time{}, fmt.Errorf("sntp out of range")
	}
	return t, nil
}

func syncViaNTP() (string, error) {
	var servers []string
	for _, k := range []string{"ntp_server0", "ntp_server1"} {
		if v := strings.TrimSpace(runCmdOut("nvram", "get", k)); v != "" {
			servers = append(servers, v)
		}
	}
	servers = append(servers, "vn.pool.ntp.org", "time.google.com", "time.cloudflare.com", "pool.ntp.org")
	seen := map[string]bool{}
	for _, srv := range servers {
		if seen[srv] {
			continue
		}
		seen[srv] = true
		if t, err := querySNTP(srv); err == nil {
			if err := setSystemClockUTC(t); err == nil {
				return "Máy chủ giờ mạng (NTP: " + srv + ")", nil
			}
		}
	}
	return "", fmt.Errorf("không kết nối được NTP")
}

func syncViaHTTPDate(urls []string, labelPrefix string) (string, error) {
	cl := &http.Client{
		Timeout: 2500 * time.Millisecond,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for _, u := range urls {
		req, err := http.NewRequest("HEAD", u, nil)
		if err != nil {
			continue
		}
		resp, err := cl.Do(req)
		if err != nil {
			continue
		}
		dateHdr := resp.Header.Get("Date")
		_ = resp.Body.Close()
		if dateHdr == "" {
			continue
		}
		t, err := http.ParseTime(dateHdr)
		if err != nil {
			continue
		}
		t = t.UTC()
		if t.Year() >= 2024 && t.Year() <= 2099 {
			if err := setSystemClockUTC(t); err == nil {
				return labelPrefix, nil
			}
		}
	}
	return "", fmt.Errorf("không lấy được HTTP Date")
}

// parseModemTimestamp parses AT+QLTS / AT+CCLK strings like:
//   "2026/12/30,11:25:00+28,0"  or  "26/12/30,18:25:00+28"
// If isUTC is true, timestamp is already UTC (e.g. Quectel AT+QLTS=1 or AT+CCLK? with CTZU=1).
// Otherwise, timestamp is local time at ±zz quarter-hours (3GPP TS 27.007 standard).
func parseModemTimestamp(raw string, isUTC bool) (time.Time, bool) {
	m := reModemClock.FindStringSubmatch(raw)
	if len(m) < 7 {
		return time.Time{}, false
	}
	yr, _ := strconv.Atoi(m[1])
	if yr < 100 {
		yr += 2000
	}
	mon, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	hr, _ := strconv.Atoi(m[4])
	min, _ := strconv.Atoi(m[5])
	sec, _ := strconv.Atoi(m[6])

	if yr < 2024 || yr > 2099 || mon < 1 || mon > 12 || day < 1 || day > 31 || hr > 23 || min > 59 || sec > 59 {
		return time.Time{}, false
	}

	if isUTC {
		return time.Date(yr, time.Month(mon), day, hr, min, sec, 0, time.UTC), true
	}

	tzStr := ""
	if len(m) >= 8 {
		tzStr = m[7]
	}
	if tzStr != "" {
		// 3GPP quarter-hour offset: +28 = +7h = +25200s
		qh, err := strconv.Atoi(tzStr)
		if err == nil && qh >= -48 && qh <= 56 && qh != 0 {
			loc := time.FixedZone("NITZ", qh*15*60)
			return time.Date(yr, time.Month(mon), day, hr, min, sec, 0, loc).UTC(), true
		}
	}

	// No non-zero quarter-hour offset reported: interpret in router's local timezone
	syncLocalTimezone()
	return time.Date(yr, time.Month(mon), day, hr, min, sec, 0, time.Local).UTC(), true
}

// syncViaSimNITZ reads accurate cellular network time from USB/M.2 3G/4G/5G modem
// WITHOUT requiring mobile data (only cellular tower signal registration is needed).
func syncViaSimNITZ() (string, error) {
	modemMu.Lock()
	defer modemMu.Unlock()

	port, _ := detectATPortLocked("")
	if port == "" {
		return "", fmt.Errorf("chưa tìm thấy modem 4G/5G")
	}

	// Identify manufacturer (Quectel has dedicated AT+QLTS=1 UTC and CTZU=1/3 distinction)
	isQuectel := false
	if out, err := sendAT(port, "AT+CGMI", 700); err == nil {
		if strings.Contains(strings.ToUpper(out), "QUECTEL") {
			isQuectel = true
		}
	}

	// Check current CTZU mode and enable automatic NITZ capture once per port if disabled
	ctzuMode := -1
	if out, err := sendAT(port, "AT+CTZU?", 700); err == nil && strings.Contains(out, "+CTZU:") {
		v := cleanATValue(out, "+CTZU:")
		if f := strings.Split(v, ","); len(f) > 0 {
			if n, perr := strconv.Atoi(strings.TrimSpace(f[0])); perr == nil {
				ctzuMode = n
			}
		}
	}

	if !nitzInitDone[port] {
		nitzInitDone[port] = true
		if ctzuMode <= 0 {
			if out, err := sendAT(port, "AT+CTZU=3", 800); err == nil && strings.Contains(out, "OK") {
				ctzuMode = 3
			} else if out, err := sendAT(port, "AT+CTZU=1", 800); err == nil && strings.Contains(out, "OK") {
				ctzuMode = 1
			}
			// SIMCom modems also need AT+CLTS=1 for NITZ
			_, _ = sendAT(port, "AT+CLTS=1", 600)
			_, _ = sendAT(port, "AT&W", 700)
		}
	}

	// 1. Quectel AT+QLTS=1 -> Unambiguous GMT/UTC network time (best accuracy!)
	if out, err := sendAT(port, "AT+QLTS=1", 900); err == nil && strings.Contains(out, "+QLTS:") {
		if utc, ok := parseModemTimestamp(out, true); ok {
			if err := setSystemClockUTC(utc); err == nil {
				return "Sóng SIM 4G/5G (không cần Data - " + port + ")", nil
			}
		}
	}

	// 2. Quectel AT+QLTS=2 -> Local network time with ±zz quarter-hour timezone offset
	if out, err := sendAT(port, "AT+QLTS=2", 900); err == nil && strings.Contains(out, "+QLTS:") {
		if utc, ok := parseModemTimestamp(out, false); ok {
			if err := setSystemClockUTC(utc); err == nil {
				return "Sóng SIM 4G/5G (không cần Data - " + port + ")", nil
			}
		}
	}

	// 3. Universal 3GPP AT+CCLK? (Quectel, Fibocom, Sierra, Foxconn, SIMCom, MeigLink, Huawei, ZTE)
	if out, err := sendAT(port, "AT+CCLK?", 900); err == nil && strings.Contains(out, "+CCLK:") {
		// Quectel quirk: CTZU=1 updates CCLK to UTC; CTZU=3 & standard 3GPP modems update CCLK to local time
		treatAsUTC := isQuectel && ctzuMode == 1
		if utc, ok := parseModemTimestamp(out, treatAsUTC); ok {
			if err := setSystemClockUTC(utc); err == nil {
				return "Sóng SIM 4G/5G (không cần Data - " + port + ")", nil
			}
		}
	}

	return "", fmt.Errorf("modem chưa nhận được giờ từ trạm sóng (cổng %s)", port)
}

func isPrivateIPv4(ipStr string) bool {
	ip := net.ParseIP(ipStr).To4()
	if ip == nil {
		return false
	}
	return ip[0] == 10 ||
		(ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) ||
		(ip[0] == 192 && ip[1] == 168)
}

// syncViaModemGateway probes RNDIS/HiLink/ECM USB 4G sticks (e.g., 192.168.8.1 / 192.168.0.1)
// whose local web server returns Date header synced from SIM NITZ even without mobile data.
func syncViaModemGateway() (string, error) {
	gw := strings.TrimSpace(runCmdOut("nvram", "get", "wan0_gateway"))
	var urls []string
	if gw != "" && isPrivateIPv4(gw) {
		urls = append(urls, "http://"+gw+"/")
	}
	if len(urls) == 0 {
		return "", fmt.Errorf("không có cổng modem cục bộ")
	}
	return syncViaHTTPDate(urls, "Modem 4G/5G cục bộ ("+gw+")")
}

// SyncTimeSmart runs the full priority cascade:
//   1. SNTP (Internet)
//   2. HTTP Date (Internet, if UDP/123 blocked)
//   3. 4G/5G SIM NITZ over AT port (NO mobile data needed!)
//   4. Local USB HiLink/RNDIS modem gateway HTTP Date (NO mobile data needed!)
func SyncTimeSmart() (source string, formatted string, ok bool) {
	timeSyncMu.Lock()
	defer timeSyncMu.Unlock()

	if src, err := syncViaNTP(); err == nil {
		ts := time.Now().Format("02/01/2006 15:04:05")
		logApp("Đồng bộ giờ thành công [%s]: %s", src, ts)
		return src, ts, true
	}

	if src, err := syncViaHTTPDate([]string{
		"http://connectivitycheck.gstatic.com/generate_204",
		"http://1.1.1.1/",
		"http://captive.apple.com/",
	}, "Máy chủ HTTP mạng"); err == nil {
		ts := time.Now().Format("02/01/2006 15:04:05")
		logApp("Đồng bộ giờ thành công [%s]: %s", src, ts)
		return src, ts, true
	}

	if src, err := syncViaSimNITZ(); err == nil {
		ts := time.Now().Format("02/01/2006 15:04:05")
		logApp("Đồng bộ giờ thành công [%s]: %s", src, ts)
		return src, ts, true
	}

	if src, err := syncViaModemGateway(); err == nil {
		ts := time.Now().Format("02/01/2006 15:04:05")
		logApp("Đồng bộ giờ thành công [%s]: %s", src, ts)
		return src, ts, true
	}

	syncLocalTimezone()
	return "", time.Now().Format("02/01/2006 15:04:05"), false
}

// startAutoTimeSyncLoop runs inside vkproxy-ctl daemon so time sync works reliably
// even when crond is disabled or when a USB 4G/5G modem finishes registering 20-45s after boot.
func startAutoTimeSyncLoop() {
	go func() {
		// Early staggered attempts after router boot (covers late USB 4G/5G modem attach)
		for _, delay := range []time.Duration{5 * time.Second, 15 * time.Second, 25 * time.Second} {
			time.Sleep(delay)
			if src, _, ok := SyncTimeSmart(); ok {
				appState.mu.Lock()
				appState.lastTimeSyncSource = src
				appState.mu.Unlock()
				break
			}
		}

		// Continuous periodic sync: fast retry (30s) until valid year >= 2025, then every 15 minutes
		for {
			wait := 15 * time.Minute
			if time.Now().Year() < 2025 {
				wait = 30 * time.Second
			}
			time.Sleep(wait)
			if src, _, ok := SyncTimeSmart(); ok {
				appState.mu.Lock()
				appState.lastTimeSyncSource = src
				appState.mu.Unlock()
			}
		}
	}()
}
