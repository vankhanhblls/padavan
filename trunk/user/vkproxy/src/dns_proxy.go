package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DNSProxyManager runs dedicated UDP+TCP DNS listeners per active proxy slot (and slot 0 for DefaultMode).
// Every DNS query is tunneled EXCLUSIVELY over that slot's loopback Xray SOCKS5 inbound (127.0.0.1:15000+slot
// or 127.0.0.1:12355) using DoH (TCP:443 to 1.1.1.1 / 8.8.8.8) with fallback to DNS-over-TCP (TCP:53).
//
// WHY THIS ELIMINATES 100% OF ISP DNS LEAKS:
// 1. NEVER uses Xray's `protocol: "dns"` outbound (which queries Xray's global DNS -> localhost -> ISP dnsmasq!).
// 2. NEVER dials the internet directly or reads /etc/resolv.conf (upstream hosts are IP literals 1.1.1.1 & 8.8.8.8).
// 3. Uses TCP:443 (DoH) first so even HTTP proxies that block CONNECT port 53 resolve DNS through the proxy!
// 4. Per-slot cache & keep-alive pools are flushed immediately when a device switches proxy, without affecting any other slot.
type DNSProxyManager struct {
	mu      sync.Mutex
	servers map[int]*slotDNSServer // slot 0 = DefaultDNS (12353 -> 12355), slot 1..200 = BaseDNSPort+slot -> BaseSocksPort+slot
}

type dnsCacheItem struct {
	resp      []byte
	expiresAt time.Time
}

type slotDNSServer struct {
	slot       int
	listenPort int
	socksAddr  string

	udpConn *net.UDPConn
	tcpLn   net.Listener
	stopCh  chan struct{}
	sem     chan struct{}

	trMu       sync.RWMutex
	transport  *http.Transport
	httpClient *http.Client

	cacheMu sync.RWMutex
	cache   map[string]dnsCacheItem
}

func newDNSProxyManager() *DNSProxyManager {
	return &DNSProxyManager{
		servers: map[int]*slotDNSServer{},
	}
}

func newSlotTransport(socksAddr string) (*http.Transport, *http.Client) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialSocks5(ctx, socksAddr, addr)
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // Works even before router NTP/SIM clock sync on first boot
		},
		ForceAttemptHTTP2:   false,
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     45 * time.Second,
		TLSHandshakeTimeout: 4 * time.Second,
	}
	cl := &http.Client{
		Transport: tr,
		Timeout:   5 * time.Second,
	}
	return tr, cl
}

func (m *DNSProxyManager) EnsureSlot(slot int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.servers[slot]; exists {
		return nil
	}

	listenPort := DefaultDNS
	socksPort := DefaultSocks
	if slot > 0 {
		listenPort = BaseDNSPort + slot
		socksPort = BaseSocksPort + slot
	}
	socksAddr := fmt.Sprintf("127.0.0.1:%d", socksPort)

	udpAddr := &net.UDPAddr{IP: net.IPv4zero, Port: listenPort}
	udpConn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		return fmt.Errorf("không mở được UDP DNS cổng %d: %v", listenPort, err)
	}
	tcpLn, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", listenPort))
	if err != nil {
		_ = udpConn.Close()
		return fmt.Errorf("không mở được TCP DNS cổng %d: %v", listenPort, err)
	}

	tr, cl := newSlotTransport(socksAddr)
	srv := &slotDNSServer{
		slot:       slot,
		listenPort: listenPort,
		socksAddr:  socksAddr,
		udpConn:    udpConn,
		tcpLn:      tcpLn,
		stopCh:     make(chan struct{}),
		sem:        make(chan struct{}, 24),
		transport:  tr,
		httpClient: cl,
		cache:      map[string]dnsCacheItem{},
	}
	m.servers[slot] = srv

	go srv.serveUDP()
	go srv.serveTCP()
	return nil
}

func (m *DNSProxyManager) StopSlot(slot int) {
	m.mu.Lock()
	srv, ok := m.servers[slot]
	if ok {
		delete(m.servers, slot)
	}
	m.mu.Unlock()
	if ok {
		srv.close()
	}
}

func (m *DNSProxyManager) ResetSlot(slot int) {
	m.mu.Lock()
	srv, ok := m.servers[slot]
	m.mu.Unlock()
	if ok {
		srv.reset()
	}
}

func (m *DNSProxyManager) ResetAll() {
	m.mu.Lock()
	list := make([]*slotDNSServer, 0, len(m.servers))
	for _, srv := range m.servers {
		list = append(list, srv)
	}
	m.mu.Unlock()
	for _, srv := range list {
		srv.reset()
	}
}

func (m *DNSProxyManager) StopAll() {
	m.mu.Lock()
	list := make([]*slotDNSServer, 0, len(m.servers))
	for slot, srv := range m.servers {
		list = append(list, srv)
		delete(m.servers, slot)
	}
	m.mu.Unlock()
	for _, srv := range list {
		srv.close()
	}
}

func (m *DNSProxyManager) SyncFromConfig(cfg Config) {
	if !cfg.Enabled || cfg.Mesh.Role == "node" {
		m.StopAll()
		return
	}
	needed := map[int]bool{}
	if cfg.DefaultMode == "proxy" && cfg.DefaultNodeID != "" {
		needed[0] = true
	}
	for _, d := range cfg.Devices {
		if d.Mode == "proxy" && d.Slot > 0 {
			needed[d.Slot] = true
		}
	}

	m.mu.Lock()
	var toStop []int
	for slot := range m.servers {
		if !needed[slot] {
			toStop = append(toStop, slot)
		}
	}
	m.mu.Unlock()

	for _, slot := range toStop {
		m.StopSlot(slot)
	}
	for slot := range needed {
		if err := m.EnsureSlot(slot); err != nil {
			logApp("Cảnh báo DNS slot %d: %v", slot, err)
		}
	}
}

func (s *slotDNSServer) close() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	if s.udpConn != nil {
		_ = s.udpConn.Close()
	}
	if s.tcpLn != nil {
		_ = s.tcpLn.Close()
	}
	s.trMu.Lock()
	if s.transport != nil {
		s.transport.CloseIdleConnections()
	}
	s.trMu.Unlock()
}

func (s *slotDNSServer) reset() {
	s.cacheMu.Lock()
	s.cache = map[string]dnsCacheItem{}
	s.cacheMu.Unlock()

	s.trMu.Lock()
	if s.transport != nil {
		s.transport.CloseIdleConnections()
	}
	s.transport, s.httpClient = newSlotTransport(s.socksAddr)
	s.trMu.Unlock()
}

func (s *slotDNSServer) serveUDP() {
	buf := make([]byte, 2048)
	for {
		n, addr, err := s.udpConn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-s.stopCh:
				return
			default:
				continue
			}
		}
		if n < 12 {
			continue
		}
		q := make([]byte, n)
		copy(q, buf[:n])

		select {
		case s.sem <- struct{}{}:
			go func(query []byte, client *net.UDPAddr) {
				defer func() { <-s.sem }()
				resp := s.resolveWire(query)
				if len(resp) < 12 {
					return
				}
				// Respect classic UDP DNS size limit; set TC bit if oversized so client retries TCP
				if len(resp) > 1232 {
					trunc := make([]byte, 12)
					copy(trunc, resp[:12])
					trunc[2] |= 0x02 // TC=1
					binary.BigEndian.PutUint16(trunc[6:8], 0)
					binary.BigEndian.PutUint16(trunc[8:10], 0)
					binary.BigEndian.PutUint16(trunc[10:12], 0)
					resp = trunc
				}
				_, _ = s.udpConn.WriteToUDP(resp, client)
			}(q, addr)
		default:
			// Concurrency limit reached; return SERVFAIL quickly instead of leaking memory
			_, _ = s.udpConn.WriteToUDP(buildDNSServFail(q), addr)
		}
	}
}

func (s *slotDNSServer) serveTCP() {
	for {
		conn, err := s.tcpLn.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return
			default:
				continue
			}
		}
		select {
		case s.sem <- struct{}{}:
			go func(c net.Conn) {
				defer func() {
					_ = c.Close()
					<-s.sem
				}()
				_ = c.SetDeadline(time.Now().Add(8 * time.Second))
				lenBuf := make([]byte, 2)
				if _, err := io.ReadFull(c, lenBuf); err != nil {
					return
				}
				qLen := int(binary.BigEndian.Uint16(lenBuf))
				if qLen < 12 || qLen > 4096 {
					return
				}
				q := make([]byte, qLen)
				if _, err := io.ReadFull(c, q); err != nil {
					return
				}
				resp := s.resolveWire(q)
				if len(resp) < 12 {
					return
				}
				out := make([]byte, 2+len(resp))
				binary.BigEndian.PutUint16(out[:2], uint16(len(resp)))
				copy(out[2:], resp)
				_, _ = c.Write(out)
			}(conn)
		default:
			_ = conn.Close()
		}
	}
}

func parseDNSQuestionKey(msg []byte) (string, bool) {
	if len(msg) < 12 {
		return "", false
	}
	qdCount := binary.BigEndian.Uint16(msg[4:6])
	if qdCount == 0 {
		return "", false
	}
	pos := 12
	var labels []string
	for pos < len(msg) {
		l := int(msg[pos])
		pos++
		if l == 0 {
			break
		}
		if l&0xC0 != 0 || pos+l > len(msg) {
			return "", false
		}
		labels = append(labels, strings.ToLower(string(msg[pos:pos+l])))
		pos += l
	}
	if pos+4 > len(msg) {
		return "", false
	}
	qType := binary.BigEndian.Uint16(msg[pos : pos+2])
	qClass := binary.BigEndian.Uint16(msg[pos+2 : pos+4])
	return fmt.Sprintf("%s|%d|%d", strings.Join(labels, "."), qType, qClass), true
}

func buildDNSServFail(query []byte) []byte {
	if len(query) < 12 {
		return nil
	}
	resp := make([]byte, len(query))
	copy(resp, query)
	resp[2] = (query[2] & 0x01) | 0x80 // QR=1, preserve RD
	resp[3] = 0x82                     // RA=1, RCODE=2 (SERVFAIL)
	binary.BigEndian.PutUint16(resp[6:8], 0)
	binary.BigEndian.PutUint16(resp[8:10], 0)
	binary.BigEndian.PutUint16(resp[10:12], 0)
	return resp
}

func (s *slotDNSServer) resolveWire(query []byte) []byte {
	if len(query) < 12 {
		return nil
	}

	// 1. Check per-slot in-memory cache
	key, cacheable := parseDNSQuestionKey(query)
	if cacheable {
		s.cacheMu.RLock()
		item, ok := s.cache[key]
		s.cacheMu.RUnlock()
		if ok && time.Now().Before(item.expiresAt) && len(item.resp) >= 12 {
			out := make([]byte, len(item.resp))
			copy(out, item.resp)
			// Restore client's 2-byte transaction ID
			out[0] = query[0]
			out[1] = query[1]
			return out
		}
	}

	// 2. Try DoH over TCP:443 through Xray loopback SOCKS5 (works on ALL proxy types including HTTP proxies!)
	var resp []byte
	var err error
	for _, dohURL := range []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"} {
		resp, err = s.queryDoH(dohURL, query)
		if err == nil && len(resp) >= 12 {
			break
		}
	}

	// 3. Fallback: Raw DNS-over-TCP port 53 through the SAME Xray loopback SOCKS5
	if len(resp) < 12 {
		for _, tcpTarget := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
			resp, err = s.queryTCPViaSocks(tcpTarget, query)
			if err == nil && len(resp) >= 12 {
				break
			}
		}
	}

	// 4. Fail-closed: NEVER fall back to local router/ISP DNS!
	if len(resp) < 12 {
		return buildDNSServFail(query)
	}

	// Ensure matching transaction ID
	resp[0] = query[0]
	resp[1] = query[1]

	// Cache NOERROR (rcode 0) or NXDOMAIN (rcode 3) briefly (45s)
	rcode := resp[3] & 0x0F
	if cacheable && (rcode == 0 || rcode == 3) {
		ttl := 45 * time.Second
		if rcode == 3 {
			ttl = 15 * time.Second
		}
		cp := make([]byte, len(resp))
		copy(cp, resp)
		s.cacheMu.Lock()
		if len(s.cache) > 400 {
			now := time.Now()
			for k, v := range s.cache {
				if now.After(v.expiresAt) {
					delete(s.cache, k)
				}
			}
			if len(s.cache) > 400 {
				s.cache = map[string]dnsCacheItem{}
			}
		}
		s.cache[key] = dnsCacheItem{resp: cp, expiresAt: time.Now().Add(ttl)}
		s.cacheMu.Unlock()
	}

	return resp
}

func (s *slotDNSServer) queryDoH(url string, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")

	s.trMu.RLock()
	cl := s.httpClient
	s.trMu.RUnlock()

	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("doh http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil || len(body) < 12 {
		return nil, fmt.Errorf("doh empty")
	}
	return body, nil
}

func (s *slotDNSServer) queryTCPViaSocks(targetAddr string, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	conn, err := dialSocks5(ctx, s.socksAddr, targetAddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3500 * time.Millisecond))

	pkt := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(pkt[:2], uint16(len(query)))
	copy(pkt[2:], query)
	if _, err := conn.Write(pkt); err != nil {
		return nil, err
	}
	lenBuf := make([]byte, 2)
	if _, err := io.ReadFull(conn, lenBuf); err != nil {
		return nil, err
	}
	rLen := int(binary.BigEndian.Uint16(lenBuf))
	if rLen < 12 || rLen > 8192 {
		return nil, fmt.Errorf("bad tcp dns len %d", rLen)
	}
	resp := make([]byte, rLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
