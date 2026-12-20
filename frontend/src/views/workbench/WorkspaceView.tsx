import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ArrowLeft, Download, File, FileText, Folder, FolderPlus, Pencil, RefreshCw, Trash2, Upload, X } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Notice, PageHeader } from "@/components/workbench/Primitives";
import { useModalFocus } from "@/components/workbench/useModalFocus";
import { agentApi, type AgentSession } from "@/lib/agent-api";
import {
  phase4AdminApi,
  type WorkspaceEntry,
  type WorkspaceFile,
  type WorkspaceListing,
} from "@/lib/agent-admin-api";
import { formatBytes } from "@/lib/format";
import { dateLabel } from "@/lib/workbench/contracts";
import type { Route } from "@/lib/workbench-types";
import { t } from "@/i18n";

type Scope = "session" | "global";

export function WorkspaceView({
  preferredSessionId,
  navigate,
}: {
  preferredSessionId: string;
  navigate: (route: Route) => void;
}): JSX.Element {
  const [sessions, setSessions] = useState<AgentSession[]>([]);
  const [scope, setScope] = useState<Scope>(preferredSessionId ? "session" : "session");
  const [sessionId, setSessionId] = useState(preferredSessionId);
  const [root, setRoot] = useState("workspace");
  const [path, setPath] = useState("");
  const [listing, setListing] = useState<WorkspaceListing | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [editing, setEditing] = useState<{ file: WorkspaceFile; content: string; saving: boolean } | null>(null);
  const [folderOpen, setFolderOpen] = useState(false);
  const [folderName, setFolderName] = useState("");
  const [renameTarget, setRenameTarget] = useState<WorkspaceEntry | null>(null);
  const [renameName, setRenameName] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<WorkspaceEntry | null>(null);
  const [busy, setBusy] = useState("");
  const uploadRef = useRef<HTMLInputElement | null>(null);
  const editorRef = useRef<HTMLDivElement | null>(null);
  const renameRef = useRef<HTMLDivElement | null>(null);
  const deleteRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    agentApi
      .listSessions(controller.signal)
      .then(list => {
        setSessions(list);
        setSessionId(current => current || list[0]?.id || "");
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, []);

  const effectiveSession = scope === "session" ? sessionId : null;
  const effectiveRoot = scope === "global" ? "global" : root;

  const load = useCallback(async (signal?: AbortSignal) => {
    if (scope === "session" && !sessionId) {
      setListing(null);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      setListing(await phase4AdminApi.listWorkspace(effectiveSession, effectiveRoot, path, signal));
    } catch (cause) {
      if (!signal?.aborted) {
        setError(cause);
        setListing(null);
      }
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [scope, sessionId, effectiveRoot, path, effectiveSession]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  useEffect(() => {
    if (scope === "global") {
      setRoot("global");
      setPath("");
    } else if (root === "global") {
      setRoot("workspace");
      setPath("");
    }
  }, [scope, root]);

  useEffect(() => {
    if (preferredSessionId && scope === "session" && !sessionId) setSessionId(preferredSessionId);
  }, [preferredSessionId, scope, sessionId]);

  useEffect(() => {
    setMessage("");
  }, [scope, sessionId, root, path]);

  const readonly = scope === "global" ? false : root !== "workspace";
  const segments = useMemo(() => (path ? path.split("/") : []), [path]);
  const roots = listing?.roots ?? (scope === "global" ? [{ root: "global", readonly: false }] : []);

  const goPath = (next: string) => {
    setPath(next);
  };

  const openFolder = (entry: WorkspaceEntry) => {
    if (entry.blocked || entry.type !== "dir") return;
    goPath(entry.path);
  };

  const openFile = async (entry: WorkspaceEntry) => {
    if (entry.blocked || entry.type !== "file") return;
    if (busy === `open:${entry.path}`) return;
    setBusy(`open:${entry.path}`);
    setError(null);
    try {
      const file = await phase4AdminApi.readWorkspaceFile(effectiveSession, effectiveRoot, entry.path);
      setEditing({ file, content: file.content, saving: false });
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const closeEditor = () => {
    if (editing && editing.content !== editing.file.content && !window.confirm(t("workspace.unsaved"))) return;
    setEditing(null);
  };

  useModalFocus(Boolean(editing), closeEditor, editorRef);
  useModalFocus(Boolean(renameTarget), () => setRenameTarget(null), renameRef);
  useModalFocus(Boolean(deleteTarget), () => setDeleteTarget(null), deleteRef);

  const saveFile = async () => {
    if (!editing || editing.file.readonly) return;
    if (editing.content.length > editing.file.read_limit_bytes) {
      setError(new Error(t("workspace.largeWrite")));
      return;
    }
    setEditing({ ...editing, saving: true });
    setError(null);
    try {
      await phase4AdminApi.writeWorkspaceFile(effectiveSession, effectiveRoot, editing.file.path, editing.content);
      const refreshed = await phase4AdminApi.readWorkspaceFile(effectiveSession, effectiveRoot, editing.file.path);
      setEditing({ file: refreshed, content: refreshed.content, saving: false });
      setMessage(t("workspace.saved", { path: refreshed.path }));
      await load();
    } catch (cause) {
      setError(cause);
      setEditing(current => current ? { ...current, saving: false } : current);
    }
  };

  const createFolder = async () => {
    const name = folderName.trim();
    if (!name || name.includes("/") || name.includes("\\") || name === "." || name === "..") {
      setError(new Error(t("workspace.nameInvalid")));
      return;
    }
    setBusy("mkdir");
    setError(null);
    try {
      await phase4AdminApi.mkdirWorkspace(effectiveSession, effectiveRoot, path ? `${path}/${name}` : name);
      setFolderOpen(false);
      setFolderName("");
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const renameEntry = async () => {
    if (!renameTarget) return;
    const name = renameName.trim();
    if (!name || name.includes("/") || name.includes("\\") || name === "." || name === "..") {
      setError(new Error(t("workspace.nameInvalid")));
      return;
    }
    const parent = renameTarget.path.includes("/") ? renameTarget.path.slice(0, renameTarget.path.lastIndexOf("/")) : "";
    setBusy("rename");
    setError(null);
    try {
      await phase4AdminApi.renameWorkspace(effectiveSession, effectiveRoot, renameTarget.path, parent ? `${parent}/${name}` : name);
      setRenameTarget(null);
      setRenameName("");
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    setBusy("delete");
    setError(null);
    try {
      await phase4AdminApi.deleteWorkspace(effectiveSession, effectiveRoot, deleteTarget.path, deleteTarget.type === "dir");
      setDeleteTarget(null);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const uploadFiles = async (files: File[]) => {
    if (files.length === 0) return;
    setBusy("upload");
    setError(null);
    try {
      const result = await phase4AdminApi.uploadWorkspace(effectiveSession, effectiveRoot, path, files);
      setMessage(t("workspace.uploaded", { count: result.uploads.length }));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
      if (uploadRef.current) uploadRef.current.value = "";
    }
  };

  return (
    <div className="page workspace-page" data-testid="page-workspace">
      <PageHeader
        title={t("workspace.title")}
        description={t("workspace.description")}
        action={<Button variant="outline" size="sm" data-testid="workspace-refresh" onClick={() => void load()}><RefreshCw size={14} />{t("workspace.refresh")}</Button>}
      />
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="workspace-message">{message}</Notice>}
      <div className="workspace-toolbar">
        <div className="segmented-control" role="group" aria-label={t("workspace.scope")}>
          <button type="button" data-testid="workspace-scope-session" className={scope === "session" ? "active" : undefined} onClick={() => { setScope("session"); setPath(""); }}>{t("workspace.scope.session", { id: effectiveSession ? effectiveSession.slice(0, 10) : "—" })}</button>
          <button type="button" data-testid="workspace-scope-global" className={scope === "global" ? "active" : undefined} onClick={() => { setScope("global"); setRoot("global"); setPath(""); }}>{t("workspace.scope.global")}</button>
        </div>
        {scope === "session" && (
          <>
            <label className="workspace-select">
              <span>{t("workspace.session")}</span>
              <select data-testid="workspace-session-select" value={sessionId} onChange={event => { setSessionId(event.target.value); setPath(""); }}>
                {sessions.length === 0 && <option value="">{t("workspace.noSessions")}</option>}
                {sessions.map(session => <option key={session.id} value={session.id}>{session.title || session.id} · {session.agent_key}</option>)}
              </select>
            </label>
            <label className="workspace-select">
              <span>{t("workspace.root")}</span>
              <select data-testid="workspace-root-select" value={root} onChange={event => { setRoot(event.target.value); setPath(""); }}>
                <option value="workspace">{t("workspace.root.workspace")}</option>
                <option value="uploads">{t("workspace.root.uploads")}</option>
                <option value="artifacts">{t("workspace.root.artifacts")}</option>
              </select>
            </label>
          </>
        )}
        {scope === "session" && !sessionId && (
          <Notice testId="workspace-no-session">{t("workspace.sessionRequired")}</Notice>
        )}
        <div className="workspace-actions">
          {!readonly && (
            <>
              <Button variant="outline" size="sm" data-testid="workspace-new-folder" onClick={() => { setFolderOpen(true); setFolderName(""); }}><FolderPlus size={14} />{t("workspace.newFolder")}</Button>
              <Button variant="outline" size="sm" data-testid="workspace-upload-button" disabled={busy === "upload"} onClick={() => uploadRef.current?.click()}><Upload size={14} />{t("workspace.upload")}</Button>
              <input ref={uploadRef} type="file" multiple hidden data-testid="workspace-upload-input" onChange={event => void uploadFiles(Array.from(event.target.files ?? []))} />
            </>
          )}
          {readonly && <Badge tone="amber">{t("workspace.readonly")}</Badge>}
        </div>
      </div>
      <nav className="workspace-breadcrumb" aria-label={t("workspace.path")}>
        {!readonly && (
          <Button variant="ghost" size="sm" data-testid="workspace-up" disabled={!path} onClick={() => goPath(path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "")}>
            <ArrowLeft size={14} />{t("workspace.parent")}
          </Button>
        )}
        <button type="button" className="workspace-crumb" data-testid="workspace-crumb-root" onClick={() => goPath("")}>
          {scope === "global" ? t("workspace.root.global") : `${root}/`}
        </button>
        {segments.map((segment, index) => (
          <button key={`${segment}-${index}`} type="button" className="workspace-crumb" onClick={() => goPath(segments.slice(0, index + 1).join("/"))}>
            / {segment}
          </button>
        ))}
        <span className="muted-copy workspace-path-label">{path || "/"}</span>
      </nav>
      {folderOpen && (
        <div className="inline-form" data-testid="workspace-folder-form">
          <input autoFocus data-testid="workspace-folder-name" aria-label={t("workspace.newFolderPrompt")} placeholder={t("workspace.newFolderPrompt")} value={folderName} onChange={event => setFolderName(event.target.value)} onKeyDown={event => { if (event.key === "Enter") void createFolder(); if (event.key === "Escape") setFolderOpen(false); }} />
          <Button size="sm" data-testid="workspace-folder-create" disabled={busy === "mkdir"} onClick={() => void createFolder()}>{t("workspace.newFolder")}</Button>
          <Button size="sm" variant="ghost" onClick={() => setFolderOpen(false)}>{t("common.cancel")}</Button>
        </div>
      )}
      {loading && <Notice>{t("workspace.loading")}</Notice>}
      {!loading && listing && listing.entries.length === 0 && <Notice testId="workspace-empty">{t("workspace.empty")}</Notice>}
      {listing && listing.entries.length > 0 && (
        <div className="data-table-wrap">
          <table className="data-table workspace-table" aria-label={t("workspace.tableAria")}>
            <thead>
              <tr>
                <th scope="col">{t("workspace.name")}</th>
                <th scope="col">{t("workspace.size")}</th>
                <th scope="col">{t("workspace.modified")}</th>
                <th scope="col">{t("workspace.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {listing.entries.map(entry => (
                <tr key={entry.path} data-testid={`workspace-entry-${entry.path}`}>
                  <td>
                    <div className="workspace-name-cell">
                      {entry.type === "dir" ? <Folder size={15} /> : entry.type === "file" ? <File size={15} /> : <FileText size={15} />}
                      {entry.type === "dir" && !entry.blocked ? (
                        <button type="button" className="text-button workspace-name-button" data-testid={`workspace-enter-${entry.path}`} onClick={() => openFolder(entry)}>{entry.name}</button>
                      ) : entry.type === "file" && !entry.blocked ? (
                        <button type="button" className="text-button workspace-name-button" data-testid={`workspace-open-${entry.path}`} aria-busy={busy === `open:${entry.path}`} onClick={() => void openFile(entry)}>{entry.name}</button>
                      ) : (
                        <span className="workspace-name-static">{entry.name}</span>
                      )}
                      {entry.blocked && <Badge tone="red">{t("workspace.symlinkBlocked")}</Badge>}
                    </div>
                  </td>
                  <td>{entry.type === "dir" ? "—" : formatBytes(entry.size)}</td>
                  <td>{dateLabel(new Date(entry.modified * 1000).toISOString())}</td>
                  <td>
                    <div className="row-actions">
                      {entry.type === "file" && !entry.blocked && (
                        <a className="text-button" href={phase4AdminApi.workspaceDownloadUrl(effectiveSession, effectiveRoot, entry.path)} download title={t("workspace.download")} aria-label={t("workspace.downloadAria", { name: entry.name })}><Download size={14} aria-hidden="true" /></a>
                      )}
                      {!readonly && !entry.blocked && (
                        <>
                          <button type="button" className="text-button" title={t("workspace.rename")} aria-label={t("workspace.renameAria", { name: entry.name })} data-testid={`workspace-rename-${entry.path}`} onClick={() => { setRenameTarget(entry); setRenameName(entry.name); }}><Pencil size={14} aria-hidden="true" /></button>
                          <button type="button" className="text-button" title={t("workspace.delete")} aria-label={t("workspace.deleteAria", { name: entry.name })} data-testid={`workspace-delete-${entry.path}`} onClick={() => setDeleteTarget(entry)}><Trash2 size={14} aria-hidden="true" /></button>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {roots.length === 0 && scope === "session" && !sessionId && (
        <p className="muted-copy">{t("workspace.noSessions")}</p>
      )}
      {scope === "session" && sessionId && (
        <p className="muted-copy workspace-hint">
          <button type="button" className="text-button" onClick={() => navigate("conversations")}>{t("nav.conversations")}</button>
        </p>
      )}

      {editing && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("workspace.editorTitle", { path: editing.file.path })} data-testid="workspace-editor">
          <button type="button" className="drawer-scrim" aria-label={t("workspace.close")} onClick={closeEditor} />
          <div className="dialog workspace-editor-dialog" ref={editorRef} tabIndex={-1}>
            <div className="dialog-heading">
              <div>
                <h2>{t("workspace.editorTitle", { path: editing.file.path })}</h2>
                <p>{formatBytes(editing.file.size)} · {editing.file.readonly ? t("workspace.readonly") : `${editing.file.sha256.slice(0, 12)}…`}</p>
              </div>
              <Button variant="ghost" size="icon-sm" aria-label={t("workspace.close")} title={t("workspace.close")} onClick={closeEditor}><X size={16} /></Button>
            </div>
            {editing.file.binary ? (
              <Notice testId="workspace-binary">{t("workspace.binary")}</Notice>
            ) : (
              <>
                {editing.file.truncated && <Notice tone="error">{t("workspace.truncated", { limit: String(editing.file.read_limit_bytes) })}</Notice>}
                <textarea
                  className="mono-textarea workspace-editor-text"
                  data-testid="workspace-editor-content"
                  aria-label={t("workspace.editorTitle", { path: editing.file.path })}
                  readOnly={editing.file.readonly}
                  value={editing.content}
                  onChange={event => setEditing(current => current ? { ...current, content: event.target.value } : current)}
                />
              </>
            )}
            <div className="dialog-actions">
              <a className="text-button" href={phase4AdminApi.workspaceDownloadUrl(effectiveSession, effectiveRoot, editing.file.path)} download><Download size={14} />{t("workspace.download")}</a>
              {!editing.file.readonly && !editing.file.binary && (
                <Button data-testid="workspace-editor-save" size="sm" disabled={editing.saving || editing.content === editing.file.content} onClick={() => void saveFile()}>{t("workspace.save")}</Button>
              )}
              <Button size="sm" variant="outline" data-testid="workspace-editor-close" onClick={closeEditor}>{t("workspace.close")}</Button>
            </div>
          </div>
        </div>
      )}
      {renameTarget && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("workspace.renameDialogAria")} data-testid="workspace-rename-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={() => setRenameTarget(null)} />
          <div className="dialog" ref={renameRef} tabIndex={-1}>
            <div className="dialog-heading"><h2>{t("workspace.rename")}</h2></div>
            <label className="field"><span>{t("workspace.renamePrompt")}</span><input autoFocus data-testid="workspace-rename-input" aria-label={t("workspace.renamePrompt")} value={renameName} onChange={event => setRenameName(event.target.value)} onKeyDown={event => { if (event.key === "Enter") void renameEntry(); if (event.key === "Escape") setRenameTarget(null); }} /></label>
            <div className="dialog-actions">
              <Button size="sm" variant="outline" onClick={() => setRenameTarget(null)}>{t("common.cancel")}</Button>
              <Button size="sm" data-testid="workspace-rename-confirm" disabled={busy === "rename"} onClick={() => void renameEntry()}>{t("workspace.rename")}</Button>
            </div>
          </div>
        </div>
      )}
      {deleteTarget && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("workspace.deleteDialogAria")} data-testid="workspace-delete-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={() => setDeleteTarget(null)} />
          <div className="dialog" ref={deleteRef} tabIndex={-1}>
            <div className="dialog-heading"><h2>{t("workspace.delete")}</h2></div>
            <p>{deleteTarget.type === "dir" ? t("workspace.deleteDirConfirm", { name: deleteTarget.name }) : t("workspace.deleteConfirm", { name: deleteTarget.name })}</p>
            <div className="dialog-actions">
              <Button size="sm" variant="outline" onClick={() => setDeleteTarget(null)}>{t("common.cancel")}</Button>
              <Button size="sm" variant="destructive" data-testid="workspace-delete-confirm" disabled={busy === "delete"} onClick={() => void confirmDelete()}>{t("workspace.delete")}</Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
