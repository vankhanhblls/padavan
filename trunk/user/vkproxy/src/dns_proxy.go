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
// ANTI-STUTTER OPTIMIZATIONS FOR WI-FI CLIENTS (iOS / Android / Laptops):
// 1. Instant NODATA (<0.1ms) for AAAA (IPv6) and HTTPS/SVCB (QUIC/H3 hint) queries when proxied:
//    Since IPv6 and UDP/443 QUIC are blocked for zero-leak, returning NODATA immediately prevents
//    phones from wasting 2-5s on IPv6 Happy Eyeballs or QUIC handshake timeouts!
// 2. Singleflight deduplication: bursts of identical queries when a Wi-Fi device wakes from sleep
//    share a single upstream DoH call instead of flooding the proxy.
// 3. Serve-Stale (Stale-While-Revalidate): expired cached records (<15 min old) are served instantly
//    in <0.1ms while refreshed asynchronously in the background -> zero Wi-Fi DNS stalls!
// 4. Stale keep-alive recovery + Hedged racing (1.1.1.1 vs 8.8.8.8 after 600ms): eliminates the
//    classic 4.5s hang when an upstream proxy silently drops an idle TCP keep-alive socket!
type DNSProxyManager struct {
	mu      sync.Mutex
	servers map[int]*slotDNSServer // slot 0 = DefaultDNS (12353 -> 12355), slot 1..200 = BaseDNSPort+slot -> BaseSocksPort+slot
}

type dnsCacheItem struct {
	resp       []byte
	freshUntil time.Time
	staleUntil time.Time
}

type inflightCall struct {
	done chan struct{}
	resp []byte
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
	gen     uint64

	sfMu     sync.Mutex
	inflight map[string]*inflightCall
}

func newDNSProxyManager() *DNSProxyManager {
	return &DNSProxyManager{
		servers: map[int]*slotDNSServer{},
	}
}

func newSlotTransport(socksAddr string) (*http.Transport, *http.Client) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialSocks5(ctx, socksAddr, addr)
			if err != nil {
				return nil, err
			}
			if tc, ok := conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
				_ = tc.SetKeepAlive(true)
				_ = tc.SetKeepAlivePeriod(10 * time.Second)
			}
			return conn, nil
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // Works even before router NTP/SIM clock sync on first boot
		},
		ForceAttemptHTTP2:   false,
		MaxIdleConns:        12,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     15 * time.Second, // Short idle timeout prevents dead half-open sockets through proxy
		TLSHandshakeTimeout: 3 * time.Second,
	}
	cl := &http.Client{
		Transport: tr,
		Timeout:   3200 * time.Millisecond,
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
	_ = udpConn.SetReadBuffer(262144)
	_ = udpConn.SetWriteBuffer(262144)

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
		sem:        make(chan struct{}, 64),
		transport:  tr,
		httpClient: cl,
		cache:      map[string]dnsCacheItem{},
		inflight:   map[string]*inflightCall{},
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
	s.gen++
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
				if tc, ok := c.(*net.TCPConn); ok {
					_ = tc.SetNoDelay(true)
				}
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

// parseDNSQuestion parses the first DNS question and returns (cacheKey, qType, questionEndOffset, ok).
func parseDNSQuestion(msg []byte) (string, uint16, int, bool) {
	if len(msg) < 12 {
		return "", 0, 0, false
	}
	qdCount := binary.BigEndian.Uint16(msg[4:6])
	if qdCount == 0 {
		return "", 0, 0, false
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
			return "", 0, 0, false
		}
		labels = append(labels, strings.ToLower(string(msg[pos:pos+l])))
		pos += l
	}
	if pos+4 > len(msg) {
		return "", 0, 0, false
	}
	qType := binary.BigEndian.Uint16(msg[pos : pos+2])
	qClass := binary.BigEndian.Uint16(msg[pos+2 : pos+4])
	return fmt.Sprintf("%s|%d|%d", strings.Join(labels, "."), qType, qClass), qType, pos + 4, true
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

// buildDNSNoData builds a valid NOERROR (RCODE=0) response with 0 answers,
// preserving ONLY the header and the question section (stripping EDNS OPT cleanly).
func buildDNSNoData(query []byte, qEnd int) []byte {
	if len(query) < 12 || qEnd < 12 || qEnd > len(query) {
		return nil
	}
	resp := make([]byte, qEnd)
	copy(resp, query[:qEnd])
	resp[2] = (query[2] & 0x01) | 0x80 // QR=1, Opcode=0, AA=0, TC=0, preserve RD
	resp[3] = 0x80                     // RA=1, Z=0, RCODE=0 (NOERROR)
	binary.BigEndian.PutUint16(resp[4:6], 1)
	binary.BigEndian.PutUint16(resp[6:8], 0)
	binary.BigEndian.PutUint16(resp[8:10], 0)
	binary.BigEndian.PutUint16(resp[10:12], 0)
	return resp
}

func patchDNSID(src []byte, q []byte) []byte {
	out := make([]byte, len(src))
	copy(out, src)
	out[0] = q[0]
	out[1] = q[1]
	return out
}

func (s *slotDNSServer) resolveWire(query []byte) []byte {
	if len(query) < 12 {
		return nil
	}

	key, qType, qEnd, cacheable := parseDNSQuestion(query)

	// 1. Instant NODATA for AAAA (type 28) and HTTPS/SVCB (types 65/64):
	//    Proxied devices block IPv6 and QUIC/UDP-443. Returning NODATA in <0.1ms eliminates
	//    mobile Wi-Fi stalls caused by IPv6 Happy Eyeballs & HTTP/3 QUIC fallback timeouts!
	if cacheable && (qType == 28 || qType == 65 || qType == 64) {
		return buildDNSNoData(query, qEnd)
	}

	// 2. Check per-slot in-memory cache (with Serve-Stale / Stale-While-Revalidate)
	if cacheable {
		now := time.Now()
		s.cacheMu.RLock()
		item, ok := s.cache[key]
		s.cacheMu.RUnlock()
		if ok && len(item.resp) >= 12 {
			if now.Before(item.freshUntil) {
				return patchDNSID(item.resp, query)
			}
			if now.Before(item.staleUntil) {
				// Return stale record immediately (0ms Wi-Fi stutter!) and refresh in background
				qCopy := make([]byte, len(query))
				copy(qCopy, query)
				go s.resolveUpstreamSingleflight(key, qCopy, true)
				return patchDNSID(item.resp, query)
			}
		}
	}

	// 3. Deduplicated upstream resolution (singleflight)
	resp := s.resolveUpstreamSingleflight(key, query, cacheable)
	if len(resp) < 12 {
		return buildDNSServFail(query)
	}
	return patchDNSID(resp, query)
}

func (s *slotDNSServer) resolveUpstreamSingleflight(key string, query []byte, cacheable bool) []byte {
	s.cacheMu.RLock()
	startGen := s.gen
	s.cacheMu.RUnlock()

	if cacheable && key != "" {
		s.sfMu.Lock()
		if call, exists := s.inflight[key]; exists {
			s.sfMu.Unlock()
			<-call.done
			return call.resp
		}
		call := &inflightCall{done: make(chan struct{})}
		s.inflight[key] = call
		s.sfMu.Unlock()

		resp := s.queryUpstreamRaced(query)
		if len(resp) >= 12 {
			s.storeCache(key, resp, startGen)
		}
		call.resp = resp
		close(call.done)

		s.sfMu.Lock()
		delete(s.inflight, key)
		s.sfMu.Unlock()
		return resp
	}

	return s.queryUpstreamRaced(query)
}

func (s *slotDNSServer) storeCache(key string, resp []byte, startGen uint64) {
	rcode := resp[3] & 0x0F
	if rcode != 0 && rcode != 3 {
		return
	}
	freshTTL := 180 * time.Second
	staleTTL := 15 * time.Minute
	if rcode == 3 { // NXDOMAIN
		freshTTL = 30 * time.Second
		staleTTL = 60 * time.Second
	}
	cp := make([]byte, len(resp))
	copy(cp, resp)
	now := time.Now()

	s.cacheMu.Lock()
	if startGen != s.gen {
		s.cacheMu.Unlock()
		return
	}
	if len(s.cache) > 1000 {
		for k, v := range s.cache {
			if now.After(v.staleUntil) {
				delete(s.cache, k)
			}
		}
		if len(s.cache) > 1000 {
			s.cache = map[string]dnsCacheItem{}
		}
	}
	s.cache[key] = dnsCacheItem{
		resp:       cp,
		freshUntil: now.Add(freshTTL),
		staleUntil: now.Add(staleTTL),
	}
	s.cacheMu.Unlock()
}

// queryUpstreamRaced executes hedged DoH queries (1.1.1.1 first; if >600ms, races 8.8.8.8 in parallel)
// with instant retry on stale keep-alive EOF, and falls back to DNS-over-TCP:53 over the same proxy.
func (s *slotDNSServer) queryUpstreamRaced(query []byte) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 3600*time.Millisecond)
	defer cancel()

	resCh := make(chan []byte, 2)

	// Primary DoH: Cloudflare 1.1.1.1 (with 1 fast retry on dead keep-alive socket)
	go func() {
		if resp, err := s.queryDoHWithRetry(ctx, "https://1.1.1.1/dns-query", query); err == nil && len(resp) >= 12 {
			select {
			case resCh <- resp:
			default:
			}
		}
	}()

	// Wait up to 600ms for primary; if slow or stalled, launch hedged Google 8.8.8.8 DoH in parallel
	hedgeTimer := time.NewTimer(600 * time.Millisecond)
	defer hedgeTimer.Stop()

	select {
	case resp := <-resCh:
		return resp
	case <-hedgeTimer.C:
		go func() {
			if resp, err := s.queryDoHWithRetry(ctx, "https://8.8.8.8/dns-query", query); err == nil && len(resp) >= 12 {
				select {
				case resCh <- resp:
				default:
				}
			}
		}()
	case <-ctx.Done():
	}

	// Wait for whichever DoH finishes first
	select {
	case resp := <-resCh:
		return resp
	case <-ctx.Done():
	}

	// Fallback: Raw DNS-over-TCP port 53 through the SAME Xray loopback SOCKS5
	for _, tcpTarget := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		if resp, err := s.queryTCPViaSocks(tcpTarget, query); err == nil && len(resp) >= 12 {
			return resp
		}
	}

	// Fail-closed: NEVER fall back to local router/ISP DNS!
	return nil
}

func (s *slotDNSServer) queryDoHWithRetry(parentCtx context.Context, url string, query []byte) ([]byte, error) {
	resp, err := s.queryDoH(parentCtx, url, query)
	if err == nil {
		return resp, nil
	}
	// If an idle keep-alive connection was closed silently by upstream proxy, close idle pool and retry once immediately
	if parentCtx.Err() == nil {
		s.trMu.RLock()
		tr := s.transport
		s.trMu.RUnlock()
		if tr != nil {
			tr.CloseIdleConnections()
		}
		return s.queryDoH(parentCtx, url, query)
	}
	return nil, err
}

func (s *slotDNSServer) queryDoH(parentCtx context.Context, url string, query []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parentCtx, 2500*time.Millisecond)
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
	ctx, cancel := context.WithTimeout(context.Background(), 2800*time.Millisecond)
	defer cancel()

	conn, err := dialSocks5(ctx, s.socksAddr, targetAddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))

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
