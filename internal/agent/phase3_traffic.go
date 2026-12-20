package agent

// Core-owned egress proxy and traffic recorder (phase 3, ADR-0036). One local
// proxy serves every agent session: it enforces the unified network policy,
// optionally records HTTP/HTTPS exchanges into the core traffic store (only when
// traffic.enabled=true), and injects a CA so Shell/WebFetch/custom HTTP/MCP
// HTTP/browser traffic is observable. Portions of the interception approach are
// adapted from prtseek v2.1.0 traffic/ (AGPL-3.0); see docs/licensing/provenance.md.

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cobble/internal/blackboard"
)

const (
	trafficMaxForwardBytes = 32 << 20
	trafficBodyTextLimit   = 16384
	trafficPreviewLimit    = 512
	// browserCaptureMaxBody hard-caps one CDP-captured request/response body so
	// a single helper stdout event stays bounded; the effective traffic limit can
	// be lower via traffic.max_body_bytes.
	browserCaptureMaxBody = 2 << 20
)

// ---- CA ----

type caAuthority struct {
	cert    *x509.Certificate
	certDER []byte
	key     *ecdsa.PrivateKey
	mu      sync.Mutex
	leaves  map[string]*tls.Certificate
}

func loadOrCreateCA(dir string) (*caAuthority, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")
	if certPEM, err := os.ReadFile(certPath); err == nil {
		if keyPEM, kerr := os.ReadFile(keyPath); kerr == nil {
			tlsCert, perr := tls.X509KeyPair(certPEM, keyPEM)
			if perr == nil {
				if parsed, err := x509.ParseCertificate(tlsCert.Certificate[0]); err == nil {
					if key, ok := tlsCert.PrivateKey.(*ecdsa.PrivateKey); ok {
						return &caAuthority{cert: parsed, certDER: tlsCert.Certificate[0], key: key, leaves: map[string]*tls.Certificate{}}, nil
					}
				}
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Cobble Agent Traffic CA", Organization: []string{"Cobble CTF Agent"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, err
	}
	return &caAuthority{cert: parsed, certDER: der, key: key, leaves: map[string]*tls.Certificate{}}, nil
}

func (ca *caAuthority) leaf(host string) (*tls.Certificate, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if c, ok := ca.leaves[host]; ok {
		return c, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(0, 0, 7),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		tpl.IPAddresses = []net.IP{ip}
	} else {
		tpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		return nil, err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der, ca.certDER}, PrivateKey: key}
	ca.leaves[host] = cert
	return cert, nil
}

// ---- proxy ----

type trafficProxy struct {
	engine     *Engine
	dataDir    string
	ca         *caAuthority
	caCertPath string
	caKeyPath  string

	mu         sync.Mutex
	srv        *http.Server
	ln         net.Listener
	addr       string
	transport  *http.Transport
	running    atomic.Bool
	lastErrStr atomic.Value
}

var nopTrafficProxy = &trafficProxy{}

func newTrafficProxy(e *Engine, dataDir string) *trafficProxy {
	dir := filepath.Join(dataDir, "traffic")
	return &trafficProxy{engine: e, dataDir: dir, caCertPath: filepath.Join(dir, "ca.crt"), caKeyPath: filepath.Join(dir, "ca.key")}
}

func (p *trafficProxy) isRunning() bool { return p != nil && p.running.Load() }

func (p *trafficProxy) listenAddr() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.addr
}

func (p *trafficProxy) lastError() string {
	if p == nil {
		return ""
	}
	if v, ok := p.lastErrStr.Load().(string); ok {
		return v
	}
	return ""
}

func (p *trafficProxy) sessionURL(sessionID string) string {
	user := sessionID
	if user == "" {
		user = "anonymous"
	}
	return "http://" + user + ":cobble@" + p.listenAddr()
}

func (p *trafficProxy) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running.Load() {
		return nil
	}
	ca, err := loadOrCreateCA(p.dataDir)
	if err != nil {
		p.lastErrStr.Store("CA generation failed: " + err.Error())
		return err
	}
	p.ca = ca
	settings := p.engine.broker.trafficSettings()
	listen := settings.Listen
	ln, err := net.Listen("tcp", listen)
	if err != nil && listen != "127.0.0.1:0" {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		p.lastErrStr.Store(err.Error())
		return err
	}
	policy := p.engine.broker.egressPolicy()
	tr := &http.Transport{
		DialContext:           policy.DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, // intercepting proxy; target trust is not enforced upstream
		DisableCompression:    true,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 0,
	}
	p.transport = tr
	p.addr = ln.Addr().String()
	p.ln = ln
	p.srv = &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 15 * time.Second}
	p.running.Store(true)
	p.lastErrStr.Store("")
	go func() {
		_ = p.srv.Serve(ln)
		p.running.Store(false)
	}()
	return nil
}

func (p *trafficProxy) stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	srv, tr := p.srv, p.transport
	p.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	if tr != nil {
		tr.CloseIdleConnections()
	}
	p.running.Store(false)
}

func (p *trafficProxy) serve(w http.ResponseWriter, r *http.Request) {
	sessionID, rootID := p.identify(r)
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r, sessionID, rootID)
		return
	}
	p.handleForward(w, r, sessionID, rootID)
}

func (p *trafficProxy) identify(r *http.Request) (string, string) {
	auth := r.Header.Get("Proxy-Authorization")
	user := ""
	if strings.HasPrefix(strings.ToLower(auth), "basic ") {
		if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(auth[6:])); err == nil {
			if idx := bytes.IndexByte(decoded, ':'); idx >= 0 {
				user = string(decoded[:idx])
			}
		}
	}
	if user == "anonymous" {
		user = ""
	}
	root := user
	if user != "" && p.engine != nil && p.engine.board != nil {
		if sess, ok, err := p.engine.board.GetAgentSession(user); err == nil && ok {
			if sess.RootSessionID != "" {
				root = sess.RootSessionID
			}
		}
	}
	return user, root
}

func (p *trafficProxy) handleConnect(w http.ResponseWriter, r *http.Request, sessionID, rootID string) {
	target := r.Host
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host = target
	}
	policy := p.engine.broker.egressPolicy()
	if err := policy.checkHostLiteral(host); err != nil {
		http.Error(w, "blocked by Cobble network policy: "+err.Error(), http.StatusForbidden)
		p.recordBlocked("CONNECT", "https", host, "", err.Error(), sessionID, rootID)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return
	}
	if _, err := conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		_ = conn.Close()
		return
	}
	tlsConn := tls.Server(conn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(chi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := chi.ServerName
			if name == "" {
				name = host
			}
			return p.ca.leaf(name)
		},
	})
	_ = tlsConn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := tlsConn.Handshake(); err != nil {
		_ = tlsConn.Close()
		return
	}
	_ = tlsConn.SetDeadline(time.Time{})
	defer tlsConn.Close()
	br := bufio.NewReader(tlsConn)
	for {
		_ = tlsConn.SetReadDeadline(time.Now().Add(120 * time.Second))
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_ = tlsConn.SetReadDeadline(time.Time{})
		req.RequestURI = ""
		if req.URL.Scheme == "" {
			req.URL.Scheme = "https"
		}
		if req.URL.Host == "" {
			req.URL.Host = target
		}
		rw := newConnResponseWriter(req, tlsConn)
		p.handleForward(rw, req, sessionID, rootID)
		_ = tlsConn.SetWriteDeadline(time.Now().Add(60 * time.Second))
		if err := rw.finalize(tlsConn); err != nil {
			return
		}
		_ = tlsConn.SetWriteDeadline(time.Time{})
		if req.Close {
			return
		}
	}
}

var hopHeaders = map[string]bool{
	"Connection": true, "Proxy-Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true,
	"Proxy-Authorization": true, "Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
}

func stripHopHeaders(h http.Header) {
	for _, conn := range h.Values("Connection") {
		for _, f := range strings.Split(conn, ",") {
			if name := strings.TrimSpace(f); name != "" {
				h.Del(name)
			}
		}
	}
	for k := range hopHeaders {
		h.Del(k)
	}
}

func (p *trafficProxy) handleForward(w http.ResponseWriter, req *http.Request, sessionID, rootID string) {
	start := time.Now()
	scheme := req.URL.Scheme
	if scheme == "" {
		scheme = "http"
	}
	host := req.URL.Host
	if host == "" {
		host = req.Host
	}
	hostname, port, err := net.SplitHostPort(host)
	if err != nil {
		hostname = host
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	policy := p.engine.broker.egressPolicy()
	if err := policy.checkHostLiteral(hostname); err != nil {
		http.Error(w, "blocked by Cobble network policy: "+err.Error(), http.StatusForbidden)
		p.recordBlocked(req.Method, scheme, hostname, port, err.Error(), sessionID, rootID)
		return
	}
	var reqBody []byte
	if req.Body != nil {
		reqBody, _ = io.ReadAll(io.LimitReader(req.Body, trafficMaxForwardBytes+1))
		_ = req.Body.Close()
	}
	if len(reqBody) > trafficMaxForwardBytes {
		reqBody = reqBody[:trafficMaxForwardBytes]
	}
	actualReqBytes := int64(len(reqBody))
	outURL := *req.URL
	outURL.Scheme = scheme
	outURL.Host = host
	outReq, err := http.NewRequestWithContext(req.Context(), req.Method, outURL.String(), bytes.NewReader(reqBody))
	if err != nil {
		http.Error(w, "proxy request error: "+err.Error(), http.StatusBadRequest)
		return
	}
	for k, vals := range req.Header {
		for _, v := range vals {
			outReq.Header.Add(k, v)
		}
	}
	stripHopHeaders(outReq.Header)
	outReq.Host = req.Host
	if outReq.Host == "" {
		outReq.Host = host
	}
	resp, err := p.transport.RoundTrip(outReq)
	if err != nil {
		msg := "upstream request failed: " + err.Error()
		http.Error(w, msg, http.StatusBadGateway)
		p.recordExchangeSized(req, scheme, hostname, port, reqBody, actualReqBytes, nil, nil, 0, http.StatusBadGateway, msg, start, sessionID, rootID)
		return
	}
	defer resp.Body.Close()
	settings := p.engine.broker.trafficSettings()
	maxCapture := settings.MaxBodyBytes
	if maxCapture <= 0 {
		maxCapture = 256 * 1024
	}
	// Tee the response: forward each chunk immediately (critical for SSE/long
	// responses) while retaining only a bounded capture for the traffic store.
	// A capture of maxCapture+1 tells InsertAgentTraffic to mark the blob as
	// truncated while preserving the real byte count in the index row.
	captureLimit := maxCapture + 1
	captured := make([]byte, 0, min(captureLimit, 4096))
	respBytes := int64(0)
	streamErr := ""
	for k, vals := range resp.Header {
		if hopHeaders[http.CanonicalHeaderKey(k)] || strings.EqualFold(k, "Content-Length") && resp.ContentLength < 0 {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	// Upstream content-length is trustworthy for a non-decoded transport and
	// lets clients stream without chunked framing. Keep it when present.
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	if req.Method != http.MethodHead {
		buf := make([]byte, 32*1024)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if len(captured) < captureLimit {
					remaining := captureLimit - len(captured)
					if len(chunk) > remaining {
						captured = append(captured, chunk[:remaining]...)
					} else {
						captured = append(captured, chunk...)
					}
				}
				respBytes += int64(n)
				if _, werr := w.Write(chunk); werr != nil {
					streamErr = "client write failed: " + werr.Error()
					if cw, ok := w.(*connResponseWriter); ok {
						cw.aborted = true
					}
					break
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if rerr != nil {
				if !errors.Is(rerr, io.EOF) {
					streamErr = "upstream read failed: " + rerr.Error()
					if cw, ok := w.(*connResponseWriter); ok {
						cw.aborted = true
					}
				}
				break
			}
		}
	}
	p.recordExchangeSized(req, scheme, hostname, port, reqBody[:min(len(reqBody), captureLimit)], actualReqBytes, resp, captured, respBytes, resp.StatusCode, streamErr, start, sessionID, rootID)
}

func (p *trafficProxy) recordBlocked(method, scheme, host, port, reason, sessionID, rootID string) {
	_, _ = p.engine.broker.recordTrafficCapture(trafficCapture{
		SessionID: sessionID, RootSessionID: rootID, Method: method, Scheme: scheme, Host: host, Port: port,
		Path: "/", URL: scheme + "://" + host + "/", Status: http.StatusForbidden, Error: reason,
		ContentType: "text/plain", Redacted: true,
	})
}

func (p *trafficProxy) recordExchange(req *http.Request, scheme, hostname, port string, reqBody []byte, resp *http.Response, respBody []byte, status int, errMsg string, start time.Time, sessionID, rootID string) {
	p.recordExchangeSized(req, scheme, hostname, port, reqBody, int64(len(reqBody)), resp, respBody, int64(len(respBody)), status, errMsg, start, sessionID, rootID)
}

func (p *trafficProxy) recordExchangeSized(req *http.Request, scheme, hostname, port string, reqBody []byte, actualReqBytes int64, resp *http.Response, respBody []byte, actualRespBytes int64, status int, errMsg string, start time.Time, sessionID, rootID string) {
	reqHeaders := req.Header.Clone()
	if reqHeaders == nil {
		reqHeaders = http.Header{}
	}
	respHeaders := http.Header{}
	if resp != nil {
		respHeaders = resp.Header.Clone()
	}
	_, _ = p.engine.broker.recordTrafficCapture(trafficCapture{
		SessionID: sessionID, RootSessionID: rootID, Method: req.Method, Scheme: scheme, Host: hostname, Port: port,
		Path: req.URL.RequestURI(), URL: scheme + "://" + hostname + req.URL.RequestURI(), Status: status,
		ReqHeaders: reqHeaders, RespHeaders: respHeaders, ReqBody: reqBody, RespBody: respBody,
		ReqBytes: actualReqBytes, RespBytes: actualRespBytes, DurationMS: time.Since(start).Milliseconds(), Error: errMsg,
	})
}

// trafficCapture is one exchange to persist in the core traffic store. Both the
// core egress proxy and the browser CDP capture path build this and share the
// same redaction, body-preview, blob and retention logic.
type trafficCapture struct {
	SessionID     string
	RootSessionID string
	Method        string
	Scheme        string
	Host          string
	Port          string
	Path          string
	URL           string
	Status        int
	ReqHeaders    http.Header
	RespHeaders   http.Header
	ReqBody       []byte
	RespBody      []byte
	ReqBytes      int64
	RespBytes     int64
	DurationMS    int64
	Error         string
	ContentType   string
	Redacted      bool
	// BodyLimit optionally lowers the configured traffic.max_body_bytes for this
	// capture (the browser helper hard-caps its per-body capture).
	BodyLimit int
}

// recordTrafficCapture is the single write path into the traffic store. It
// applies the current traffic settings (enabled flag, max body, redaction,
// query secrets, retention) identically for proxy and CDP captures.
func (b *ToolBroker) recordTrafficCapture(c trafficCapture) (int64, error) {
	settings := b.trafficSettings()
	if !settings.Enabled {
		return 0, nil
	}
	entry := blackboard.AgentTrafficEntry{
		SessionID: c.SessionID, RootSessionID: c.RootSessionID, Method: c.Method, Scheme: c.Scheme, Host: c.Host, Port: c.Port,
		Path: c.Path, URL: c.URL, Status: c.Status, DurationMS: c.DurationMS, Error: c.Error,
	}
	reqHeaders := http.Header{}
	for k, vals := range c.ReqHeaders {
		for _, v := range vals {
			reqHeaders.Add(http.CanonicalHeaderKey(k), v)
		}
	}
	respHeaders := http.Header{}
	for k, vals := range c.RespHeaders {
		for _, v := range vals {
			respHeaders.Add(http.CanonicalHeaderKey(k), v)
		}
	}
	contentType := c.ContentType
	if contentType == "" {
		contentType = respHeaders.Get("Content-Type")
	}
	// The capture is already bounded by the caller; keep the configured body
	// limit for blob storage (InsertAgentTraffic truncates and flags).
	maxBody := settings.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 262144
	}
	if c.BodyLimit > 0 && c.BodyLimit < maxBody {
		maxBody = c.BodyLimit
	}
	redact := settings.Redact
	redactedReq := c.ReqBody
	redactedResp := c.RespBody
	if c.Redacted {
		entry.Redacted = true
	}
	if redact {
		redactHeaderSet(reqHeaders, settings.RedactHeaders)
		redactHeaderSet(respHeaders, settings.RedactHeaders)
		entry.Redacted = true
		redactedReq = redactBodyBytes(c.ReqBody, reqHeaders.Get("Content-Type"), redact)
		redactedResp = redactBodyBytes(c.RespBody, contentType, redact)
	}
	if strings.Contains(c.Path, "?") || strings.Contains(c.URL, "?") {
		entry.Path = redactQuery(entry.Path, redact)
		entry.URL = redactQuery(entry.URL, redact)
	}
	reqJSON, _ := json.Marshal(headersToMap(reqHeaders))
	respJSON, _ := json.Marshal(headersToMap(respHeaders))
	entry.ReqHeadersJSON, entry.RespHeadersJSON = string(reqJSON), string(respJSON)
	entry.ReqBytes, entry.RespBytes = c.ReqBytes, c.RespBytes
	entry.ContentType = contentType
	if isTextualBody(redactedReq, reqHeaders.Get("Content-Type")) {
		entry.ReqPreview = truncateText(string(redactedReq), trafficPreviewLimit)
		entry.ReqBodyText = truncateText(string(redactedReq), trafficBodyTextLimit)
	} else if len(redactedReq) > 0 {
		// Binary bodies stay in the blob (base64 via traffic_blob); never put raw
		// bytes in text preview columns/search output.
		entry.ReqPreview = fmt.Sprintf("[binary request body: %d bytes]", len(c.ReqBody))
	}
	if isTextualBody(redactedResp, contentType) {
		entry.RespPreview = truncateText(string(redactedResp), trafficPreviewLimit)
		entry.RespBodyText = truncateText(string(redactedResp), trafficBodyTextLimit)
	} else if len(redactedResp) > 0 {
		entry.RespPreview = fmt.Sprintf("[binary response body: %d bytes]", len(c.RespBody))
	}
	id, err := b.board.InsertAgentTraffic(entry, redactedReq, redactedResp, maxBody)
	_, _, _ = b.board.CleanupAgentTraffic(settings.RetainSeconds, settings.MaxEntries, settings.QuotaBytes)
	return id, err
}

// browserCaptureJSON is the capture record emitted by the browser helper over
// stdout. Bodies are base64 so binary payloads are never corrupted or logged as
// text; the core bounds decoding and applies redaction before storing.
type browserCaptureJSON struct {
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Status      int               `json:"status"`
	ReqHeaders  map[string]string `json:"req_headers"`
	RespHeaders map[string]string `json:"resp_headers"`
	ReqBodyB64  string            `json:"req_body_b64"`
	RespBodyB64 string            `json:"resp_body_b64"`
	ReqBytes    int64             `json:"req_bytes"`
	RespBytes   int64             `json:"resp_bytes"`
	DurationMS  int64             `json:"duration_ms"`
	Error       string            `json:"error"`
	Blocked     bool              `json:"blocked"`
}

// recordBrowserCapture parses one helper capture event and stores it under the
// core-owned session/root attribution (never trusting helper-supplied session
// ids). Disallowed requests are recorded as 403 blocked rows with no headers or
// bodies, mirroring the proxy's recordBlocked semantics.
func (b *ToolBroker) recordBrowserCapture(sessionID, rootID string, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var rec browserCaptureJSON
	if err := json.Unmarshal(raw, &rec); err != nil {
		return
	}
	u, err := url.Parse(strings.TrimSpace(rec.URL))
	if err != nil || u == nil || u.User != nil {
		return
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return
	}
	host := u.Hostname()
	if host == "" || u.Host == "" {
		return
	}
	port := u.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	method := strings.ToUpper(strings.TrimSpace(rec.Method))
	if method == "" {
		method = http.MethodGet
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	fullURL := scheme + "://" + u.Host + path
	settings := b.trafficSettings()
	if !settings.Enabled {
		return
	}
	maxBody := settings.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 262144
	}
	if maxBody > browserCaptureMaxBody {
		maxBody = browserCaptureMaxBody
	}
	duration := rec.DurationMS
	if duration < 0 {
		duration = 0
	}
	if rec.Blocked {
		reason := strings.TrimSpace(rec.Error)
		if reason == "" {
			reason = "blocked by Cobble network policy"
		}
		if !strings.HasPrefix(reason, "blocked by Cobble network policy") {
			reason = "blocked by Cobble network policy: " + reason
		}
		_, _ = b.recordTrafficCapture(trafficCapture{
			SessionID: sessionID, RootSessionID: rootID, Method: method, Scheme: scheme, Host: host, Port: port,
			Path: path, URL: fullURL, Status: http.StatusForbidden, Error: truncateText(reason, 1000),
			DurationMS: duration, ContentType: "text/plain", Redacted: true, BodyLimit: maxBody,
		})
		return
	}
	reqBody := decodeCaptureBody(rec.ReqBodyB64, maxBody+1)
	respBody := decodeCaptureBody(rec.RespBodyB64, maxBody+1)
	reqBytes := rec.ReqBytes
	if reqBytes < int64(len(reqBody)) {
		reqBytes = int64(len(reqBody))
	}
	respBytes := rec.RespBytes
	if respBytes < int64(len(respBody)) {
		respBytes = int64(len(respBody))
	}
	status := rec.Status
	if status < 0 || status > 999 {
		status = 0
	}
	_, _ = b.recordTrafficCapture(trafficCapture{
		SessionID: sessionID, RootSessionID: rootID, Method: method, Scheme: scheme, Host: host, Port: port,
		Path: path, URL: fullURL, Status: status,
		ReqHeaders: headerMapToHTTP(rec.ReqHeaders), RespHeaders: headerMapToHTTP(rec.RespHeaders),
		ReqBody: reqBody, RespBody: respBody, ReqBytes: reqBytes, RespBytes: respBytes,
		DurationMS: duration, Error: truncateText(rec.Error, 1000), BodyLimit: maxBody,
	})
}

func decodeCaptureBody(b64 string, limit int) []byte {
	b64 = strings.TrimSpace(b64)
	if b64 == "" {
		return nil
	}
	if limit <= 0 {
		limit = trafficBodyTextLimit
	}
	dec := base64.NewDecoder(base64.StdEncoding, strings.NewReader(b64))
	data, err := io.ReadAll(io.LimitReader(dec, int64(limit)))
	if err != nil {
		return nil
	}
	return data
}

func headerMapToHTTP(in map[string]string) http.Header {
	h := http.Header{}
	for k, v := range in {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if len(v) > 16384 {
			v = v[:16384]
		}
		h.Add(http.CanonicalHeaderKey(key), v)
	}
	return h
}

func (p *trafficProxy) cleanup(settings TrafficSettings) {
	_, _, _ = p.engine.board.CleanupAgentTraffic(settings.RetainSeconds, settings.MaxEntries, settings.QuotaBytes)
}

func headersToMap(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, v := range h {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func redactHeaderSet(h http.Header, names []string) {
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(strings.TrimSpace(n))] = true
	}
	for k := range h {
		if want[strings.ToLower(k)] {
			h[k] = []string{"[REDACTED]"}
		}
	}
}

func redactQuery(raw string, redact bool) string {
	if !redact {
		return raw
	}
	idx := strings.Index(raw, "?")
	if idx < 0 {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	changed := false
	for k := range q {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "token") || strings.Contains(lk, "key") || strings.Contains(lk, "pass") || strings.Contains(lk, "secret") || lk == "auth" {
			q.Set(k, "[REDACTED]")
			changed = true
		}
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func isTextualBody(body []byte, contentType string) bool {
	if len(body) == 0 {
		return false
	}
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") ||
		strings.Contains(ct, "javascript") || strings.Contains(ct, "x-www-form-urlencoded") {
		return true
	}
	if bytes.IndexByte(body, 0) >= 0 {
		return false
	}
	return true
}

func redactBodyBytes(body []byte, contentType string, redact bool) []byte {
	if !redact || !isTextualBody(body, contentType) {
		return body
	}
	return []byte(RedactResearchText(string(body)))
}

// ---- connResponseWriter ----

// connResponseWriter streams an HTTP/1.1 response directly to the hijacked TLS
// connection. It writes headers on WriteHeader and body chunks as they arrive
// (chunked when no Content-Length), so HTTPS SSE/long responses are not
// buffered. finalize terminates a healthily finished chunked body; an aborted
// stream leaves the chunk sequence unterminated so the client observes a
// truncated response instead of a valid-but-short one.
type connResponseWriter struct {
	req         *http.Request
	conn        net.Conn
	header      http.Header
	status      int
	wroteHeader bool
	chunked     bool
	bodyAllowed bool
	aborted     bool
	finished    bool
	writeErr    error
}

func newConnResponseWriter(req *http.Request, conn net.Conn) *connResponseWriter {
	return &connResponseWriter{req: req, conn: conn, header: http.Header{}, status: http.StatusOK}
}

func (w *connResponseWriter) Header() http.Header { return w.header }

func (w *connResponseWriter) bodyIsAllowed() bool {
	if w.req.Method == http.MethodHead {
		return false
	}
	if w.status == http.StatusNoContent || w.status == http.StatusNotModified {
		return false
	}
	return !(w.status >= 100 && w.status < 200)
}

func (w *connResponseWriter) ensureHeader() error {
	if w.wroteHeader {
		return w.writeErr
	}
	w.wroteHeader = true
	w.bodyAllowed = w.bodyIsAllowed()
	h := w.header.Clone()
	stripHopHeaders(h)
	if !w.bodyAllowed {
		h.Del("Transfer-Encoding")
	} else if h.Get("Content-Length") == "" {
		w.chunked = true
		h.Set("Transfer-Encoding", "chunked")
	}
	statusText := http.StatusText(w.status)
	if statusText == "" {
		statusText = "Status"
	}
	if _, err := fmt.Fprintf(w.conn, "HTTP/1.1 %d %s\r\n", w.status, statusText); err != nil {
		w.writeErr = err
		return err
	}
	if err := h.Write(w.conn); err != nil {
		w.writeErr = err
		return err
	}
	if _, err := io.WriteString(w.conn, "\r\n"); err != nil {
		w.writeErr = err
		return err
	}
	return nil
}

func (w *connResponseWriter) WriteHeader(status int) {
	if w.wroteHeader || w.finished {
		return
	}
	w.status = status
	_ = w.ensureHeader()
}

func (w *connResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	if !w.bodyAllowed || len(p) == 0 {
		return len(p), nil
	}
	if w.chunked {
		if _, err := fmt.Fprintf(w.conn, "%x\r\n", len(p)); err != nil {
			w.writeErr = err
			return 0, err
		}
		if _, err := w.conn.Write(p); err != nil {
			w.writeErr = err
			return 0, err
		}
		if _, err := io.WriteString(w.conn, "\r\n"); err != nil {
			w.writeErr = err
			return 0, err
		}
		return len(p), nil
	}
	n, err := w.conn.Write(p)
	if err != nil {
		w.writeErr = err
	}
	return n, err
}

func (w *connResponseWriter) Flush() {}

func (w *connResponseWriter) finalize(conn net.Conn) error {
	if w.finished {
		return w.writeErr
	}
	w.finished = true
	if !w.wroteHeader {
		_ = w.ensureHeader()
	}
	if w.writeErr != nil {
		return w.writeErr
	}
	if w.aborted {
		return io.ErrUnexpectedEOF
	}
	if w.bodyAllowed && w.chunked {
		if _, err := io.WriteString(conn, "0\r\n\r\n"); err != nil {
			w.writeErr = err
			return err
		}
	}
	return nil
}

// ---- helpers for traffic_* tools ----

func parseTrafficScope(scope, sessionID, rootID string) (string, string, string) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", "session":
		return "session", sessionID, rootID
	case "root":
		return "root", sessionID, rootID
	case "global":
		return "global", sessionID, rootID
	default:
		return "", sessionID, rootID
	}
}

func trafficSHA(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

var errTrafficProxyStopped = errors.New("traffic proxy is not running")

// ensure imports stay referenced.
var _ = pem.EncodeToMemory
