import {
  Activity,
  Bot,
  BookOpen,
  BrainCircuit,
  CircleGauge,
  Database,
  FileText,
  FolderOpen,
  GitBranch,
  Library,
  ListChecks,
  LogOut,
  Menu,
  MessageSquare,
  Monitor,
  Moon,
  Network,
  Plus,
  ScrollText,
  Search,
  Settings,
  ShieldCheck,
  Sun,
  Wrench,
  X,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { apiSource } from "@/lib/workbench-api";
import type { Route, WorkbenchData } from "@/lib/workbench-types";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/Button";
import { Status } from "@/components/workbench/Primitives";
import type { ThemeMode } from "@/lib/theme";
import { t } from "@/i18n";

const navigation: Array<{ route: Route; label: string; icon: typeof CircleGauge; group: "workspace" | "capabilities" | "system" }> = [
  { route: "overview", label: t("nav.overview"), icon: CircleGauge, group: "workspace" },
  { route: "conversations", label: t("nav.conversations"), icon: MessageSquare, group: "workspace" },
  { route: "tasks", label: t("nav.tasks"), icon: ListChecks, group: "workspace" },
  { route: "challenges", label: t("nav.challenges"), icon: ShieldCheck, group: "workspace" },
  { route: "contest-import", label: t("nav.contestImport"), icon: Library, group: "workspace" },
  { route: "graph", label: t("nav.graph"), icon: GitBranch, group: "workspace" },
  { route: "reports", label: t("nav.reports"), icon: FileText, group: "workspace" },
  { route: "evidence", label: t("nav.evidence"), icon: Database, group: "workspace" },
  { route: "workspace", label: t("nav.workspace"), icon: FolderOpen, group: "workspace" },
  { route: "tools", label: t("nav.tools"), icon: Wrench, group: "capabilities" },
  { route: "skills", label: t("nav.skills"), icon: BookOpen, group: "capabilities" },
  { route: "mcp", label: t("nav.mcp"), icon: Network, group: "capabilities" },
  { route: "models", label: t("nav.models"), icon: BrainCircuit, group: "capabilities" },
  { route: "agents", label: t("nav.agents"), icon: Bot, group: "capabilities" },
  { route: "settings", label: t("nav.settings"), icon: Settings, group: "system" },
  { route: "audit", label: t("nav.audit"), icon: ScrollText, group: "system" },
];
const groups: Array<{ id: "workspace" | "capabilities" | "system"; label: string }> = [
  { id: "workspace", label: t("nav.group.workspace") },
  { id: "capabilities", label: t("nav.group.capabilities") },
  { id: "system", label: t("nav.group.system") },
];

export function WorkbenchShell({
  route,
  data,
  navigate,
  newSession,
  projects,
  activeProject,
  onSelectProject,
  children,
  username,
  onLogout,
  themeMode,
  onCycleTheme,
}: {
  route: Route;
  data: WorkbenchData;
  navigate: (r: Route) => void;
  newSession: () => void;
  projects: WorkbenchData["projects"];
  activeProject: WorkbenchData["projects"][number] | undefined;
  onSelectProject: (id: string) => void;
  children: ReactNode;
  username: string | null;
  onLogout: () => void;
  themeMode: ThemeMode;
  onCycleTheme: () => void;
}) {
  const [drawer, setDrawer] = useState(false);
  const [search, setSearch] = useState(false);
  const [userMenu, setUserMenu] = useState(false);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const pending = data.approvals.filter(a => a.status === "pending").length;
  const activeNav = navigation.find(item => item.route === (route === "agent-settings" ? "settings" : route === "agent-tools" ? "tools" : route));
  const pageTitle = activeNav?.label ?? t("nav.overview");

  useEffect(() => {
    if (!userMenu) return;
    const onClick = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) setUserMenu(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setUserMenu(false);
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "b") {
        event.preventDefault();
        document.body.classList.toggle("sidebar-collapsed");
      }
    };
    document.addEventListener("mousedown", onClick);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onClick);
      document.removeEventListener("keydown", onKey);
    };
  }, [userMenu]);

  const themeIcon = themeMode === "light" ? <Sun size={16} /> : themeMode === "dark" ? <Moon size={16} /> : <Monitor size={16} />;
  const themeLabel = themeMode === "light" ? t("theme.light") : themeMode === "dark" ? t("theme.dark") : t("theme.system");

  const sidebar = (
    <>
      <div className="brand">
        <div className="brand-mark" aria-hidden="true"><span /><span /><span /></div>
        <div><strong>Cobble</strong><small>{t("shell.tagline")}</small></div>
        <Button variant="ghost" size="icon-sm" className="ml-auto lg:hidden" aria-label={t("shell.closeNavigation")} onClick={() => setDrawer(false)}><X size={18} /></Button>
      </div>
      <div className="project-switcher">
        <span className="project-icon">{(activeProject?.name ?? "?").slice(0, 2).toUpperCase()}</span>
        <span>
          <strong>{activeProject?.name ?? t("shell.noProject")}</strong>
          <small>{import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? t("shell.localTestMode") : activeProject ? t("shell.projectMeta", { environment: activeProject.environment, revision: activeProject.revision }) : t("shell.remoteBackend")}</small>
        </span>
      </div>
      {projects.length > 1 && <select className="project-select" data-testid="project-select" aria-label={t("shell.selectProject")} value={activeProject?.id ?? ""} onChange={event => onSelectProject(event.target.value)}>{projects.map(project => <option key={project.id} value={project.id}>{project.name}</option>)}</select>}
      <Button className="new-session" data-testid="shell-new-conversation" onClick={() => { setDrawer(false); newSession(); }}><Plus size={16} />{t("shell.newConversation")}</Button>
      <nav className="sidebar-nav" aria-label={t("shell.mainNavigation")}>
        {groups.map(group => (
          <div className="nav-group" key={group.id} data-testid={`nav-group-${group.id}`}>
            <span className="nav-label">{group.label}</span>
            {navigation.filter(i => i.group === group.id).map(item => {
              const Icon = item.icon;
              const active = route === item.route || (item.route === "tools" && route === "agent-tools") || (item.route === "settings" && route === "agent-settings");
              return (
                <button key={item.route} data-testid={`nav-${item.route}`} aria-current={active ? "page" : undefined} className={cn("nav-item", active && "active")} onClick={() => { navigate(item.route); setDrawer(false); }}>
                  <Icon size={17} /><span>{item.label}</span>
                  {item.route === "conversations" && pending > 0 && <span className="nav-count">{pending}</span>}
                </button>
              );
            })}
          </div>
        ))}
      </nav>
      <div className="sidebar-footer">
        <div className="runtime"><span className="runtime-icon"><Activity size={15} /></span><span><strong>{t("shell.remoteApiConnected")}</strong><small>{t("shell.workerHealthNotProjected")}</small></span></div>
        <div className="api-source"><span />{apiSource.label}</div>
      </div>
    </>
  );
  return (
    <div className={cn("workbench", route === "conversations" && "chat-route")}>
      <aside className="sidebar">{sidebar}</aside>
      {drawer && (
        <div className="drawer-layer lg:hidden">
          <button aria-label={t("shell.closeNavigation")} className="drawer-scrim" onClick={() => setDrawer(false)} />
          <aside className="mobile-sidebar">{sidebar}</aside>
        </div>
      )}
      <section className="main-shell">
        <div className="topbar">
          <Button variant="ghost" size="icon" className="lg:hidden" data-testid="open-navigation" aria-label={t("shell.openNavigation")} onClick={() => setDrawer(true)}><Menu size={20} /></Button>
          <span className="topbar-title">{pageTitle}</span>
          <button className="global-search" data-testid="global-search" onClick={() => setSearch(!search)}><Search size={16} /><span>{t("shell.searchWorkspace")}</span><kbd>⌘ K</kbd></button>
          <div className="topbar-meta">
            <Status value="remote" />
            <span className="topbar-mono">COBBLE // CTF</span>
            <Button variant="ghost" size="icon-sm" data-testid="theme-toggle" aria-label={t("theme.label")} title={`${t("theme.label")}: ${themeLabel}`} onClick={onCycleTheme}>{themeIcon}</Button>
            <div className="user-menu" ref={menuRef}>
              <button type="button" className="avatar" data-testid="shell-user-menu" aria-label={t("shell.userMenu")} aria-haspopup="menu" aria-expanded={userMenu} onClick={() => setUserMenu(current => !current)}>
                {(username ?? "CO").slice(0, 2).toUpperCase()}
              </button>
              {userMenu && (
                <div className="user-menu-panel" role="menu" data-testid="shell-user-panel">
                  <span className="user-menu-name">{t("shell.connectedAs", { username: username ?? "—" })}</span>
                  <button type="button" role="menuitem" data-testid="shell-user-settings" onClick={() => { setUserMenu(false); navigate("settings"); }}>{t("shell.account")}</button>
                  <button type="button" role="menuitem" data-testid="shell-user-logout" onClick={() => { setUserMenu(false); onLogout(); }}><LogOut size={14} />{t("shell.logout")}</button>
                </div>
              )}
            </div>
          </div>
        </div>
        {search && (
          <div className="command-search">
            <Search size={18} />
            <input autoFocus data-testid="global-search-input" aria-label={t("shell.searchWorkspace")} placeholder={t("shell.jumpPlaceholder")} onChange={e => { const found = navigation.find(i => i.label.toLowerCase().includes(e.target.value.toLowerCase())); if (found && e.target.value.length > 1) { navigate(found.route); setSearch(false); } }} />
            <Button variant="ghost" size="icon-sm" aria-label={t("shell.closeSearch")} onClick={() => setSearch(false)}><X size={16} /></Button>
          </div>
        )}
        <main className={cn("main-content", route === "conversations" && "conversation-main")} data-testid="main-content">{children}</main>
      </section>
    </div>
  );
}
