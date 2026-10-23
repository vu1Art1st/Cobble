package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testUID      = "xue"
	testPassword = "s3cret"
	// md5(md5("xue") + salt + "s3cret")
	testDigest = "4adb011fd39b7d7aac663136ff82668c"
)

func TestLoginDigest(t *testing.T) {
	got := LoginDigest(testUID, testPassword)
	if got != testDigest {
		t.Fatalf("digest mismatch: got %s want %s", got, testDigest)
	}
	if len(got) != 32 {
		t.Fatalf("digest length: got %d want 32", len(got))
	}
}

func TestValidateObjectID(t *testing.T) {
	valid := "65711f4e2b1c3d4e5f607182"
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{valid, true},
		{strings.ToUpper(valid), false}, // must be lowercase
		{"short", false},
		{valid[:23], false},
		{valid + "0", false},
		{"zzzzzzzzzzzzzzzzzzzzzzzz", false},
		{"", false},
		{valid + "!!", false},
	} {
		err := ValidateObjectID(tc.id)
		if tc.want && err != nil {
			t.Errorf("ValidateObjectID(%q): unexpected error %v", tc.id, err)
		}
		if !tc.want && !errors.Is(err, ErrInvalidObjectID) {
			t.Errorf("ValidateObjectID(%q): want ErrInvalidObjectID, got %v", tc.id, err)
		}
	}
}

// mockPlatform is a configurable platform double.
type mockPlatform struct {
	listCalls  atomic.Int32
	loginCalls atomic.Int32
	listErr    atomic.Value // string: business err to return when not authed
	badSig     string       // sig value logins hand out (default "good")
	failList   int32        // number of leading HTTP 500s to emit
}

func newTestClient(t *testing.T, mp *mockPlatform, mutate func(*Config)) *Client {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		mp.loginCalls.Add(1)
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(400)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		if got := r.PostForm.Get("uid"); got != testUID {
			writeJSON(w, 200, fmt.Sprintf(`{"err":"invalid_param","msg":"uid %q"}`, got))
			return
		}
		if got := r.PostForm.Get("pass"); got != testDigest {
			writeJSON(w, 200, `{"err":"wrong password","msg":"digest mismatch"}`)
			return
		}
		sig := mp.badSig
		if sig == "" {
			sig = "good"
		}
		writeJSON(w, 200, fmt.Sprintf(`{"err":null,"uid":%q,"sig":%q}`, testUID, sig))
		http.SetCookie(w, &http.Cookie{Name: "uid", Value: testUID})
		http.SetCookie(w, &http.Cookie{Name: "sig", Value: sig})
	})

	mux.HandleFunc("/api/challenge/list", func(w http.ResponseWriter, r *http.Request) {
		n := mp.listCalls.Add(1)
		if fails := atomic.LoadInt32(&mp.failList); fails > 0 && n <= fails {
			w.WriteHeader(500)
			return
		}
		if r.URL.Query().Get("problem_type") != "CTF" {
			writeJSON(w, 200, `{"err":"invalid_param","msg":"problem_type"}`)
			return
		}
		if !hasGoodCookie(r) {
			if v, _ := mp.listErr.Load().(string); v != "" {
				writeJSON(w, 200, fmt.Sprintf(`{"err":%q}`, v))
			} else {
				writeJSON(w, 200, `{"err":"login_required"}`)
			}
			return
		}
		writeJSON(w, 200, `{"err":null,"problems":[{"pid":"65711f4e2b1c3d4e5f607182","title":"rev1","score":100,"tags":["rev"]}]}`)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := Config{
		BaseURL:              srv.URL,
		UID:                  testUID,
		Password:             testPassword,
		AuthBackoff:          time.Millisecond,
		NetworkBackoff:       time.Millisecond,
		AllowPrivateNetworks: true,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func hasGoodCookie(r *http.Request) bool {
	uid, _ := r.Cookie("uid")
	sig, _ := r.Cookie("sig")
	return uid != nil && uid.Value == testUID && sig != nil && sig.Value == "good"
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprint(w, body)
}

// M1 acceptance: a missing session makes the client transparently go back to
// LOGIN, re-authenticate, and retry the call exactly once.
func TestListChallengesReloginsOnce(t *testing.T) {
	mp := &mockPlatform{}
	c := newTestClient(t, mp, nil)

	problems, err := c.ListChallenges(context.Background())
	if err != nil {
		t.Fatalf("ListChallenges: %v", err)
	}
	if len(problems) != 1 || problems[0].Title != "rev1" {
		t.Fatalf("unexpected problems: %+v", problems)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("login calls: got %d want 1", got)
	}
	if got := c.LoginCount(); got != 1 {
		t.Fatalf("client login count: got %d want 1", got)
	}
}

// M1 acceptance with the Chinese variant of the not-logged-in error.
func TestListChallengesReloginOnChineseErr(t *testing.T) {
	mp := &mockPlatform{}
	mp.listErr.Store("未登录")
	c := newTestClient(t, mp, nil)

	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatalf("ListChallenges with Chinese err: %v", err)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("login calls: got %d want 1", got)
	}
}

// M1 acceptance: the re-login loop is bounded — no infinite spin even if the
// platform keeps rejecting the fresh session.
func TestAuthLoopIsBounded(t *testing.T) {
	mp := &mockPlatform{}
	mp.badSig = "always-bad" // login succeeds, but the sig never satisfies /list
	c := newTestClient(t, mp, func(cfg *Config) { cfg.MaxAuthAttempts = 3 })

	_, err := c.ListChallenges(context.Background())
	if !errors.Is(err, ErrAuthLoop) {
		t.Fatalf("want ErrAuthLoop, got %v", err)
	}
	if got := mp.loginCalls.Load(); got != 3 {
		t.Fatalf("login calls: got %d want 3 (bounded)", got)
	}
	if got := mp.listCalls.Load(); got != 4 {
		t.Fatalf("list calls: got %d want 4 (initial + 3 retries)", got)
	}
}

func TestNetworkRetryOn5xx(t *testing.T) {
	mp := &mockPlatform{failList: 2}
	c := newTestClient(t, mp, func(cfg *Config) { cfg.MaxNetworkRetries = 3 })

	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatalf("ListChallenges after 500s: %v", err)
	}
	// 2 HTTP-500 attempts, 1 login_required after recovery, 1 success.
	if got := mp.listCalls.Load(); got != 4 {
		t.Fatalf("list calls: got %d want 4", got)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("login calls: got %d want 1", got)
	}
}

func TestUnauthorizedNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(403)
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL, UID: testUID, Password: testPassword, NetworkBackoff: time.Millisecond, AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.ListChallenges(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want ErrUnauthorized, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls: got %d want 1 (auth errors never retried)", got)
	}
}

func TestSubmitFlagFlow(t *testing.T) {
	var gotPID, gotFlag, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			writeJSON(w, 200, fmt.Sprintf(`{"err":null,"uid":%q,"sig":"good"}`, testUID))
		case "/api/challenge/submit_flag":
			r.ParseForm()
			gotPID, gotFlag, gotCT = r.PostForm.Get("pid"), r.PostForm.Get("flag"), r.Header.Get("Content-Type")
			if gotFlag == "flag{right}" {
				writeJSON(w, 200, `{"err":null,"score":100,"msg":"ok"}`)
			} else {
				writeJSON(w, 200, `{"err":"wrong_flag","msg":"nope"}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL, UID: testUID, Password: testPassword, AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}

	res, err := c.SubmitFlag(context.Background(), "65711f4e2b1c3d4e5f607182", "flag{right}")
	if err != nil {
		t.Fatalf("SubmitFlag: %v", err)
	}
	if res.Score != 100 || gotPID != "65711f4e2b1c3d4e5f607182" || !strings.HasPrefix(gotCT, "application/x-www-form-urlencoded") {
		t.Fatalf("submit flow: res=%+v pid=%q ct=%q", res, gotPID, gotCT)
	}

	_, err = c.SubmitFlag(context.Background(), "65711f4e2b1c3d4e5f607182", "flag{wrong}")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsWrongFlag() {
		t.Fatalf("want wrong_flag APIError, got %v", err)
	}

	_, err = c.SubmitFlag(context.Background(), "not-an-objectid", "flag{x}")
	if !errors.Is(err, ErrInvalidObjectID) {
		t.Fatalf("want ErrInvalidObjectID, got %v", err)
	}
}

func TestCookiePersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cookiePath := filepath.Join(dir, "cookies.json")

	mp := &mockPlatform{}
	c1 := newTestClient(t, mp, func(cfg *Config) { cfg.CookiePath = cookiePath })
	if _, err := c1.ListChallenges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cookiePath); err != nil {
		t.Fatalf("cookie file not written: %v", err)
	}

	// Second client against the same base URL: cookies are still valid.
	c2, err := New(c1.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.ListChallenges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("fresh client should reuse persisted cookies, logins=%d", got)
	}
}

func TestLoginSucceedsWhenCookiePersistenceFails(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mp := &mockPlatform{}
	c := newTestClient(t, mp, func(cfg *Config) {
		cfg.CookiePath = filepath.Join(blocker, "cookies.json")
	})
	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatalf("cookie persistence failure must not fail login/list: %v", err)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("login calls=%d want 1", got)
	}
}

func TestExpiredCookiesForceRelogin(t *testing.T) {
	dir := t.TempDir()
	cookiePath := filepath.Join(dir, "cookies.json")
	stale := fmt.Sprintf(`{"uid":%q,"sig":"good","saved_at":%d}`, testUID, time.Now().Add(-49*time.Hour).Unix())
	if err := os.WriteFile(cookiePath, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}

	mp := &mockPlatform{}
	c := newTestClient(t, mp, func(cfg *Config) { cfg.CookiePath = cookiePath; cfg.CookieTTL = 48 * time.Hour })
	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("expired cookies must trigger re-login, logins=%d", got)
	}
}

func TestCookieFromOtherBaseURLIsIgnored(t *testing.T) {
	dir := t.TempDir()
	cookiePath := filepath.Join(dir, "cookies.json")
	stale := fmt.Sprintf(`{"base_url":"http://old.invalid","uid":%q,"sig":"good","saved_at":%d}`, testUID, time.Now().Unix())
	if err := os.WriteFile(cookiePath, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}

	mp := &mockPlatform{}
	c := newTestClient(t, mp, func(cfg *Config) { cfg.CookiePath = cookiePath })
	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := mp.loginCalls.Load(); got != 1 {
		t.Fatalf("cookie from another base URL must force re-login, logins=%d", got)
	}
}

func TestDownloadAttachmentPolicy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/files/chal.zip" {
			w.Write([]byte("ZIPDATA"))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	dir := t.TempDir()
	c, err := New(Config{BaseURL: srv.URL, UID: testUID, Password: testPassword, AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}

	// Same-origin: allowed.
	dest, err := c.DownloadAttachment(context.Background(), srv.URL+"/files/chal.zip", dir)
	if err != nil {
		t.Fatalf("same-origin download: %v", err)
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "ZIPDATA" {
		t.Fatalf("download content: %q", data)
	}

	// Cross-origin: denied.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer other.Close()
	if _, err := c.DownloadAttachment(context.Background(), other.URL+"/evil", dir); !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("cross-origin: want ErrForbiddenHost, got %v", err)
	}

	// Metadata endpoint: always denied, even if whitelisted by mistake.
	if _, err := c.DownloadAttachment(context.Background(), "http://169.254.169.254/latest/meta-data", dir); !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("metadata: want ErrForbiddenHost, got %v", err)
	}

	// Bad scheme: denied.
	if _, err := c.DownloadAttachment(context.Background(), "file:///etc/passwd", dir); !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("file scheme: want ErrForbiddenHost, got %v", err)
	}
}

func TestEnsureWithinBlocksSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := ensureWithin(dir, filepath.Join(link, "evil.bin")); err == nil {
		t.Fatal("symlink escape must be rejected")
	}
	if err := ensureWithin(dir, filepath.Join(dir, "ok.bin")); err != nil {
		t.Fatalf("normal path rejected: %v", err)
	}
}

func TestLooksLikeHTMLHandlesShortPrefixes(t *testing.T) {
	for _, body := range []string{"<html", "<!doctype", "  <HTML>", "\xef\xbb\xbf<!DOCTYPE html>"} {
		if !looksLikeHTML([]byte(body)) {
			t.Fatalf("expected HTML prefix for %q", body)
		}
	}
	for _, body := range []string{"", "<", "<htm", "<!doc", "x<html", "{}"} {
		if looksLikeHTML([]byte(body)) {
			t.Fatalf("unexpected HTML prefix for %q", body)
		}
	}
}

func FuzzLooksLikeHTMLNeverPanics(f *testing.F) {
	for _, seed := range []string{"", "<html", "<!doc", "<!doctype", "  <HTML>", "text"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = looksLikeHTML(data)
	})
}

func TestForbiddenIPRejectsPrivateAndSpecialRanges(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"224.0.0.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",
	} {
		if !isForbiddenIP(net.ParseIP(raw)) {
			t.Errorf("expected %s to be forbidden", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if isForbiddenIP(net.ParseIP(raw)) {
			t.Errorf("expected %s to be public", raw)
		}
	}
}

func TestRedirectToMetadataEndpointIsDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	}))
	defer srv.Close()
	c, err := New(Config{
		BaseURL:              srv.URL,
		UID:                  testUID,
		Password:             testPassword,
		AllowPrivateNetworks: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DownloadAttachment(context.Background(), srv.URL+"/chal.zip", t.TempDir()); !errors.Is(err, ErrForbiddenHost) {
		t.Fatalf("redirect: want ErrForbiddenHost, got %v", err)
	}
}

func TestPrivatePlatformOriginIsTrusted(t *testing.T) {
	mp := &mockPlatform{}
	c := newTestClient(t, mp, func(cfg *Config) { cfg.AllowPrivateNetworks = false })
	if _, err := c.ListChallenges(context.Background()); err != nil {
		t.Fatalf("private platform origin should be trusted: %v", err)
	}
}
