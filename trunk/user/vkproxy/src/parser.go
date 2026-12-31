package main

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func makeNodeID(protocol, host string, port int, cred, path string) string {
	h := md5.Sum([]byte(fmt.Sprintf("%s|%s|%d|%s|%s", protocol, host, port, cred, path)))
	return "n" + hex.EncodeToString(h[:])[:10]
}

func decodeBase64Flexible(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return string(b), nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return string(b), nil
	}
	raw := strings.TrimRight(s, "=")
	if b, err := base64.RawStdEncoding.DecodeString(raw); err == nil {
		return string(b), nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil {
		return string(b), nil
	}
	return "", fmt.Errorf("invalid base64")
}

// ParseBulkText parses multi-line proxy/VPN URIs or Base64 subscription blobs.
// defaultRawProto is used for bare ip:port or ip:port:user:pass lines ("socks5" or "http").
func ParseBulkText(text string, defaultRawProto string, subID string) ([]ProxyNode, []string) {
	if defaultRawProto != "http" && defaultRawProto != "socks5" {
		defaultRawProto = "socks5"
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, nil
	}

	// If the whole text has no scheme and no whitespace/colons, try Base64 decode (typical VPN subscription).
	if !strings.Contains(trimmed, "://") && !strings.Contains(trimmed, ":") && len(trimmed) > 16 {
		if dec, err := decodeBase64Flexible(trimmed); err == nil && (strings.Contains(dec, "://") || strings.Contains(dec, ":")) {
			trimmed = dec
		}
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	var nodes []ProxyNode
	var errs []string
	seen := map[string]bool{}

	for idx, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		node, err := parseSingleLine(line, defaultRawProto, subID)
		if err != nil {
			errs = append(errs, fmt.Sprintf("Dòng %d: %v", idx+1, err))
			continue
		}
		if seen[node.ID] {
			continue
		}
		seen[node.ID] = true
		nodes = append(nodes, node)
	}
	return nodes, errs
}

func parseSingleLine(line, defaultRawProto, subID string) (ProxyNode, error) {
	lower := strings.ToLower(line)
	switch {
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMess(line, subID)
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESS(line, subID)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojan(line, subID)
	case strings.HasPrefix(lower, "ss://"):
		return parseShadowsocks(line, subID)
	case strings.HasPrefix(lower, "socks5://"), strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks4://"):
		return parseSocksOrHTTP(line, subID)
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return parseSocksOrHTTP(line, subID)
	default:
		return parseBareProxy(line, defaultRawProto, subID)
	}
}

func parseVMess(line, subID string) (ProxyNode, error) {
	payload := line[len("vmess://"):]
	decoded, err := decodeBase64Flexible(payload)
	if err != nil {
		return ProxyNode{}, fmt.Errorf("VMess base64 không hợp lệ")
	}
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(decoded), &raw); err != nil {
		return ProxyNode{}, fmt.Errorf("VMess JSON không hợp lệ")
	}
	getStr := func(k string) string {
		v, ok := raw[k]
		if !ok || v == nil {
			return ""
		}
		switch t := v.(type) {
		case string:
			return strings.TrimSpace(t)
		case float64:
			return strconv.Itoa(int(t))
		default:
			return fmt.Sprintf("%v", t)
		}
	}
	host := getStr("add")
	port, _ := strconv.Atoi(getStr("port"))
	uuid := getStr("id")
	if host == "" || port <= 0 || uuid == "" {
		return ProxyNode{}, fmt.Errorf("VMess thiếu add/port/id")
	}
	aid, _ := strconv.Atoi(getStr("aid"))
	netType := strings.ToLower(getStr("net"))
	if netType == "" {
		netType = "tcp"
	}
	sec := getStr("scy")
	if sec == "" {
		sec = "auto"
	}
	tlsMode := strings.ToLower(getStr("tls"))
	if tlsMode == "" {
		tlsMode = "none"
	}
	name := getStr("ps")
	if name == "" {
		name = fmt.Sprintf("VMess %s:%d", host, port)
	}
	path := getStr("path")
	n := ProxyNode{
		ID:          makeNodeID("vmess", host, port, uuid, path),
		Name:        name,
		Protocol:    "vmess",
		RawURI:      line,
		Host:        host,
		Port:        port,
		UUID:        uuid,
		AlterID:     aid,
		Security:    sec,
		Network:     netType,
		TLS:         tlsMode,
		SNI:         getStr("sni"),
		HostHeader:  getStr("host"),
		Path:        path,
		Fingerprint: getStr("fp"),
		ALPN:        getStr("alpn"),
		SubID:       subID,
		Status:      "untested",
	}
	if n.SNI == "" && n.TLS == "tls" && n.HostHeader != "" {
		n.SNI = n.HostHeader
	}
	return n, nil
}

func parseVLESS(line, subID string) (ProxyNode, error) {
	u, err := url.Parse(line)
	if err != nil {
		return ProxyNode{}, fmt.Errorf("VLESS URL lỗi")
	}
	host := u.Hostname()
	port, _ := strconv.Atoi(u.Port())
	uuid := u.User.Username()
	if host == "" || port <= 0 || uuid == "" {
		return ProxyNode{}, fmt.Errorf("VLESS thiếu uuid/host/port")
	}
	q := u.Query()
	netType := strings.ToLower(q.Get("type"))
	if netType == "" {
		netType = "tcp"
	}
	tlsMode := strings.ToLower(q.Get("security"))
	if tlsMode == "" {
		tlsMode = "none"
	}
	name, _ := url.QueryUnescape(u.Fragment)
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("VLESS %s:%d", host, port)
	}
	path := q.Get("path")
	svc := q.Get("serviceName")
	n := ProxyNode{
		ID:          makeNodeID("vless", host, port, uuid, path+svc+q.Get("pbk")),
		Name:        name,
		Protocol:    "vless",
		RawURI:      line,
		Host:        host,
		Port:        port,
		UUID:        uuid,
		Security:    q.Get("encryption"),
		Network:     netType,
		TLS:         tlsMode,
		SNI:         q.Get("sni"),
		HostHeader:  q.Get("host"),
		Path:        path,
		ServiceName: svc,
		Fingerprint: q.Get("fp"),
		PublicKey:   q.Get("pbk"),
		ShortID:     q.Get("sid"),
		Flow:        q.Get("flow"),
		ALPN:        q.Get("alpn"),
		SubID:       subID,
		Status:      "untested",
	}
	if n.Security == "" {
		n.Security = "none"
	}
	return n, nil
}

func parseTrojan(line, subID string) (ProxyNode, error) {
	u, err := url.Parse(line)
	if err != nil {
		return ProxyNode{}, fmt.Errorf("Trojan URL lỗi")
	}
	host := u.Hostname()
	port, _ := strconv.Atoi(u.Port())
	pass := u.User.Username()
	if host == "" || port <= 0 || pass == "" {
		return ProxyNode{}, fmt.Errorf("Trojan thiếu mật khẩu/host/port")
	}
	q := u.Query()
	netType := strings.ToLower(q.Get("type"))
	if netType == "" {
		netType = "tcp"
	}
	tlsMode := strings.ToLower(q.Get("security"))
	if tlsMode == "" {
		tlsMode = "tls"
	}
	name, _ := url.QueryUnescape(u.Fragment)
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("Trojan %s:%d", host, port)
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("peer")
	}
	n := ProxyNode{
		ID:          makeNodeID("trojan", host, port, pass, q.Get("path")+q.Get("serviceName")),
		Name:        name,
		Protocol:    "trojan",
		RawURI:      line,
		Host:        host,
		Port:        port,
		Password:    pass,
		Network:     netType,
		TLS:         tlsMode,
		SNI:         sni,
		HostHeader:  q.Get("host"),
		Path:        q.Get("path"),
		ServiceName: q.Get("serviceName"),
		Fingerprint: q.Get("fp"),
		ALPN:        q.Get("alpn"),
		SubID:       subID,
		Status:      "untested",
	}
	return n, nil
}

func parseShadowsocks(line, subID string) (ProxyNode, error) {
	rest := line[len("ss://"):]
	name := ""
	if i := strings.Index(rest, "#"); i >= 0 {
		name, _ = url.QueryUnescape(rest[i+1:])
		rest = rest[:i]
	}
	if i := strings.Index(rest, "?"); i >= 0 {
		rest = rest[:i]
	}
	var method, password, host string
	var port int
	if strings.Contains(rest, "@") {
		parts := strings.SplitN(rest, "@", 2)
		userPart := parts[0]
		hostPort := parts[1]
		if !strings.Contains(userPart, ":") {
			if dec, err := decodeBase64Flexible(userPart); err == nil {
				userPart = dec
			}
		} else {
			if udec, err := url.QueryUnescape(userPart); err == nil {
				userPart = udec
			}
		}
		mp := strings.SplitN(userPart, ":", 2)
		if len(mp) != 2 {
			return ProxyNode{}, fmt.Errorf("SS thiếu method:password")
		}
		method, password = mp[0], mp[1]
		u, err := url.Parse("ss://" + hostPort)
		if err != nil {
			return ProxyNode{}, fmt.Errorf("SS host:port lỗi")
		}
		host = u.Hostname()
		port, _ = strconv.Atoi(u.Port())
	} else {
		dec, err := decodeBase64Flexible(rest)
		if err != nil {
			return ProxyNode{}, fmt.Errorf("SS base64 lỗi")
		}
		at := strings.LastIndex(dec, "@")
		if at < 0 {
			return ProxyNode{}, fmt.Errorf("SS định dạng lỗi")
		}
		mp := strings.SplitN(dec[:at], ":", 2)
		if len(mp) != 2 {
			return ProxyNode{}, fmt.Errorf("SS thiếu method:password")
		}
		method, password = mp[0], mp[1]
		u, err := url.Parse("ss://" + dec[at+1:])
		if err != nil {
			return ProxyNode{}, fmt.Errorf("SS host:port lỗi")
		}
		host = u.Hostname()
		port, _ = strconv.Atoi(u.Port())
	}
	if host == "" || port <= 0 || method == "" {
		return ProxyNode{}, fmt.Errorf("SS thiếu thông tin")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("SS %s:%d", host, port)
	}
	return ProxyNode{
		ID:       makeNodeID("ss", host, port, method+":"+password, ""),
		Name:     name,
		Protocol: "ss",
		RawURI:   line,
		Host:     host,
		Port:     port,
		Method:   method,
		Password: password,
		SubID:    subID,
		Status:   "untested",
	}, nil
}

func parseSocksOrHTTP(line, subID string) (ProxyNode, error) {
	u, err := url.Parse(line)
	if err != nil {
		return ProxyNode{}, fmt.Errorf("Proxy URL lỗi")
	}
	proto := strings.ToLower(u.Scheme)
	if proto == "socks" {
		proto = "socks5"
	}
	host := u.Hostname()
	port, _ := strconv.Atoi(u.Port())
	if host == "" || port <= 0 {
		return ProxyNode{}, fmt.Errorf("Thiếu host hoặc port")
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	name, _ := url.QueryUnescape(u.Fragment)
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("%s %s:%d", strings.ToUpper(proto), host, port)
	}
	return ProxyNode{
		ID:       makeNodeID(proto, host, port, user+":"+pass, ""),
		Name:     name,
		Protocol: proto,
		RawURI:   line,
		Host:     host,
		Port:     port,
		Username: user,
		Password: pass,
		SubID:    subID,
		Status:   "untested",
	}, nil
}

func parseBareProxy(line, defaultProto, subID string) (ProxyNode, error) {
	name := ""
	if i := strings.Index(line, "#"); i >= 0 {
		name = strings.TrimSpace(line[i+1:])
		line = strings.TrimSpace(line[:i])
	}
	// user:pass@ip:port
	if strings.Contains(line, "@") {
		return parseSocksOrHTTP(defaultProto+"://"+line, subID)
	}
	parts := strings.Split(line, ":")
	var host, user, pass string
	var port int
	switch len(parts) {
	case 2:
		host = strings.TrimSpace(parts[0])
		port, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	case 4:
		host = strings.TrimSpace(parts[0])
		port, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
		user = strings.TrimSpace(parts[2])
		pass = strings.TrimSpace(parts[3])
	default:
		return ProxyNode{}, fmt.Errorf("Không nhận diện được định dạng proxy")
	}
	if host == "" || port <= 0 || port > 65535 {
		return ProxyNode{}, fmt.Errorf("IP/Port không hợp lệ")
	}
	if name == "" {
		name = fmt.Sprintf("%s %s:%d", strings.ToUpper(defaultProto), host, port)
	}
	return ProxyNode{
		ID:       makeNodeID(defaultProto, host, port, user+":"+pass, ""),
		Name:     name,
		Protocol: defaultProto,
		RawURI:   line,
		Host:     host,
		Port:     port,
		Username: user,
		Password: pass,
		SubID:    subID,
		Status:   "untested",
	}, nil
}

// BuildNodeURI reconstructs a standard shareable URI from a ProxyNode so edited nodes
// always export cleanly with updated parameters.
func BuildNodeURI(n ProxyNode) string {
	proto := strings.ToLower(strings.TrimSpace(n.Protocol))
	hostPort := fmt.Sprintf("%s:%d", n.Host, n.Port)
	if strings.Contains(n.Host, ":") && !strings.HasPrefix(n.Host, "[") {
		hostPort = fmt.Sprintf("[%s]:%d", n.Host, n.Port)
	}
	frag := ""
	if strings.TrimSpace(n.Name) != "" {
		frag = "#" + url.QueryEscape(n.Name)
	}

	switch proto {
	case "vmess":
		obj := map[string]interface{}{
			"v":    "2",
			"ps":   n.Name,
			"add":  n.Host,
			"port": strconv.Itoa(n.Port),
			"id":   n.UUID,
			"aid":  strconv.Itoa(n.AlterID),
			"scy":  n.Security,
			"net":  n.Network,
			"type": "none",
			"host": n.HostHeader,
			"path": n.Path,
			"tls":  n.TLS,
			"sni":  n.SNI,
			"alpn": n.ALPN,
			"fp":   n.Fingerprint,
		}
		if obj["scy"] == "" {
			obj["scy"] = "auto"
		}
		if obj["net"] == "" {
			obj["net"] = "tcp"
		}
		if obj["tls"] == "none" {
			obj["tls"] = ""
		}
		b, _ := json.Marshal(obj)
		return "vmess://" + base64.StdEncoding.EncodeToString(b)

	case "vless":
		q := url.Values{}
		if n.Security != "" {
			q.Set("encryption", n.Security)
		} else {
			q.Set("encryption", "none")
		}
		if n.Network != "" {
			q.Set("type", n.Network)
		}
		if n.TLS != "" && n.TLS != "none" {
			q.Set("security", n.TLS)
		}
		if n.SNI != "" {
			q.Set("sni", n.SNI)
		}
		if n.HostHeader != "" {
			q.Set("host", n.HostHeader)
		}
		if n.Path != "" {
			q.Set("path", n.Path)
		}
		if n.ServiceName != "" {
			q.Set("serviceName", n.ServiceName)
		}
		if n.Fingerprint != "" {
			q.Set("fp", n.Fingerprint)
		}
		if n.PublicKey != "" {
			q.Set("pbk", n.PublicKey)
		}
		if n.ShortID != "" {
			q.Set("sid", n.ShortID)
		}
		if n.Flow != "" {
			q.Set("flow", n.Flow)
		}
		if n.ALPN != "" {
			q.Set("alpn", n.ALPN)
		}
		qs := q.Encode()
		if qs != "" {
			qs = "?" + qs
		}
		return fmt.Sprintf("vless://%s@%s%s%s", url.User(n.UUID).String(), hostPort, qs, frag)

	case "trojan":
		q := url.Values{}
		if n.Network != "" {
			q.Set("type", n.Network)
		}
		if n.TLS != "" {
			q.Set("security", n.TLS)
		}
		if n.SNI != "" {
			q.Set("sni", n.SNI)
		}
		if n.HostHeader != "" {
			q.Set("host", n.HostHeader)
		}
		if n.Path != "" {
			q.Set("path", n.Path)
		}
		if n.ServiceName != "" {
			q.Set("serviceName", n.ServiceName)
		}
		if n.Fingerprint != "" {
			q.Set("fp", n.Fingerprint)
		}
		if n.ALPN != "" {
			q.Set("alpn", n.ALPN)
		}
		qs := q.Encode()
		if qs != "" {
			qs = "?" + qs
		}
		return fmt.Sprintf("trojan://%s@%s%s%s", url.User(n.Password).String(), hostPort, qs, frag)

	case "ss":
		cred := base64.StdEncoding.EncodeToString([]byte(n.Method + ":" + n.Password))
		return fmt.Sprintf("ss://%s@%s%s", cred, hostPort, frag)

	case "socks5", "socks4", "http", "https":
		auth := ""
		if n.Username != "" || n.Password != "" {
			auth = url.UserPassword(n.Username, n.Password).String() + "@"
		}
		return fmt.Sprintf("%s://%s%s%s", proto, auth, hostPort, frag)

	default:
		if n.RawURI != "" {
			return n.RawURI
		}
		return hostPort
	}
}
