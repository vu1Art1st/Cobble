package agent

// Phase 3 tool ecosystem: one core-owned container for the recording/egress
// proxy, PTY sessions, browser sessions, MCP connections, skills and per-session
// unlock state. Everything is created lazily and closed on session end/drain or
// process shutdown. All execution still goes through ToolBroker.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"cobble/internal/tools"
)

type ecosystem struct {
	engine  *Engine
	dataDir string
	skills  *skillManager
	mcp     *mcpManager

	workerTools        map[string]tools.Tool
	workerManifestPath string
	workerErr          string

	mu       sync.Mutex
	traffic  *trafficProxy
	pty      *ptyManager
	browser  *browserManager
	frida    *fridaManager
	unlocked map[string]map[string]bool
	gated    map[string]bool
	gatedAt  int64
}

func newEcosystem(e *Engine) *ecosystem {
	dataDir := filepath.Dir(strings.TrimSuffix(e.cfg.SessionsDir, string(os.PathSeparator)))
	if dataDir == "" || dataDir == "." {
		dataDir = filepath.Join("var", "data")
	}
	eco := &ecosystem{
		engine: e, dataDir: dataDir,
		unlocked: map[string]map[string]bool{},
	}
	eco.skills = newSkillManager(e)
	eco.mcp = newMCPManager(e)
	eco.pty = newPTYManager(e)
	eco.browser = newBrowserManager(e)
	eco.frida = newFridaManager(e)
	manifestPath := strings.TrimSpace(os.Getenv("COBBLE_TOOLS_MANIFEST"))
	if manifestPath == "" {
		manifestPath = filepath.Join(e.cfg.RepoRoot, "tools", "manifest.json")
	} else if !filepath.IsAbs(manifestPath) {
		manifestPath = filepath.Join(e.cfg.RepoRoot, manifestPath)
	}
	eco.workerManifestPath = manifestPath
	if m, err := tools.LoadManifest(manifestPath); err == nil {
		eco.workerTools = map[string]tools.Tool{}
		for _, t := range m.Tools {
			eco.workerTools[t.Name] = t
		}
	} else {
		eco.workerErr = err.Error()
	}
	return eco
}

// ensureTrafficProxy starts the core egress proxy (network policy gate + traffic
// recorder) on first use. It is idempotent.
func (eco *ecosystem) ensureTrafficProxy() (*trafficProxy, error) {
	eco.mu.Lock()
	defer eco.mu.Unlock()
	if eco.traffic != nil {
		if eco.traffic.isRunning() {
			return eco.traffic, nil
		}
	}
	p := newTrafficProxy(eco.engine, eco.dataDir)
	if err := p.start(); err != nil {
		// Remember the failed proxy so repeated calls do not spin up listeners.
		eco.traffic = p
		return nopTrafficProxy, err
	}
	eco.traffic = p
	return p, nil
}

// proxyEndpoint returns the per-session authenticated proxy URL and CA path.
func (eco *ecosystem) proxyEndpoint(sessionID string) (string, string, bool) {
	p, err := eco.ensureTrafficProxy()
	if err != nil || p == nil || !p.isRunning() {
		return "", "", false
	}
	return p.sessionURL(sessionID), p.caCertPath, true
}

func (eco *ecosystem) proxyStatus() map[string]any {
	eco.mu.Lock()
	p := eco.traffic
	eco.mu.Unlock()
	out := map[string]any{"running": false, "listen": "", "ca_cert": "", "last_error": ""}
	if p == nil {
		return out
	}
	out["running"] = p.isRunning()
	out["listen"] = p.listenAddr()
	out["ca_cert"] = p.caCertPath
	out["last_error"] = p.lastError()
	return out
}

func (eco *ecosystem) unlockMCP(sessionID string, servers []string) {
	if len(servers) == 0 {
		return
	}
	eco.mu.Lock()
	defer eco.mu.Unlock()
	if eco.unlocked[sessionID] == nil {
		eco.unlocked[sessionID] = map[string]bool{}
	}
	for _, s := range servers {
		s = strings.TrimSpace(s)
		if s != "" {
			eco.unlocked[sessionID]["mcp:"+s] = true
		}
	}
}

func (eco *ecosystem) unlockTool(sessionID, tool string) {
	eco.mu.Lock()
	defer eco.mu.Unlock()
	if eco.unlocked[sessionID] == nil {
		eco.unlocked[sessionID] = map[string]bool{}
	}
	eco.unlocked[sessionID]["tool:"+tool] = true
}

func (eco *ecosystem) toolUnlocked(sessionID, tool string) bool {
	eco.mu.Lock()
	defer eco.mu.Unlock()
	return eco.unlocked[sessionID] != nil && eco.unlocked[sessionID]["tool:"+tool]
}

func (eco *ecosystem) unlockedMCP(sessionID, server string) bool {
	eco.mu.Lock()
	defer eco.mu.Unlock()
	return eco.unlocked[sessionID] != nil && eco.unlocked[sessionID]["mcp:"+server]
}

// mcpGatedServers returns MCP server names referenced by any skill's `mcps`
// frontmatter. Those servers stay hidden from the model until the skill is
// loaded in the session.
func (eco *ecosystem) mcpGatedServers() map[string]bool {
	eco.mu.Lock()
	cached := eco.gated
	eco.mu.Unlock()
	if cached != nil {
		return cached
	}
	gated := map[string]bool{}
	if eco.skills != nil {
		for _, s := range eco.skills.list() {
			for _, m := range s.MCPs {
				gated[m] = true
			}
		}
	}
	eco.mu.Lock()
	eco.gated = gated
	eco.mu.Unlock()
	return gated
}

// mcpAllowedForSessionID is the session-aware gating check.
func (eco *ecosystem) mcpAllowedForSessionID(sessionID, server string) bool {
	if eco.engine == nil {
		return true
	}
	if !eco.mcpGatedServers()[server] {
		return true
	}
	return eco.unlockedMCP(sessionID, server)
}

// cleanupSession kills PTYs, browser sessions and managed Frida CLI sessions
// owned by one agent session. It is called when a run ends/cancels and when a
// root turn drains its descendants.
func (eco *ecosystem) cleanupSession(sessionID string) {
	eco.mu.Lock()
	pty, browser, frida := eco.pty, eco.browser, eco.frida
	eco.mu.Unlock()
	if pty != nil {
		pty.closeSession(sessionID)
	}
	if browser != nil {
		browser.closeSession(sessionID)
	}
	if frida != nil {
		frida.closeSession(sessionID)
	}
	eco.mu.Lock()
	delete(eco.unlocked, sessionID)
	eco.mu.Unlock()
	if eco.mcp != nil {
		eco.mcp.closeSession(sessionID)
	}
}

// Close terminates the proxy and all live sessions (process shutdown).
func (eco *ecosystem) Close() {
	eco.mu.Lock()
	proxy, pty, browser, frida := eco.traffic, eco.pty, eco.browser, eco.frida
	eco.mu.Unlock()
	if proxy != nil {
		proxy.stop()
	}
	if pty != nil {
		pty.closeAll()
	}
	if browser != nil {
		browser.closeAll()
	}
	if frida != nil {
		frida.closeAll()
	}
	if eco.mcp != nil {
		eco.mcp.closeAll()
	}
}

// sortedKeys is a tiny deterministic helper used by tests/status output.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var _ = json.Marshal
