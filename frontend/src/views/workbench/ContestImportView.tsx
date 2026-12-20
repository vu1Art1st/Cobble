import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { BookOpen, Download, FileText, Plus, RefreshCw, Search, Trash2, X } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Notice, PageHeader } from "@/components/workbench/Primitives";
import { useModalFocus } from "@/components/workbench/useModalFocus";
import { agentApi, type AgentSession } from "@/lib/agent-api";
import { phase4AdminApi, type LibraryChallenge } from "@/lib/agent-admin-api";
import { queueLibraryDraft } from "@/lib/chat-draft-bridge";
import { formatBytes } from "@/lib/format";
import { dateLabel } from "@/lib/workbench/contracts";
import { t } from "@/i18n";

interface PreviewState {
  challengeId: string;
  name: string;
  content: string;
  binary: boolean;
  loading: boolean;
}

function statementText(challenge: LibraryChallenge): string {
  const parts = [`# ${challenge.title}`];
  if (challenge.description.trim()) parts.push(challenge.description.trim());
  const meta: string[] = [];
  if (challenge.category) meta.push(challenge.category);
  if (challenge.source) meta.push(challenge.source);
  if (challenge.flag_format) meta.push(challenge.flag_format);
  if (meta.length > 0) parts.push(meta.join(" · "));
  return `\n\n${parts.join("\n\n")}\n`;
}

export function ContestImportView({
  selectSession,
  newSession,
}: {
  selectSession: (id: string) => void;
  newSession: () => void;
}): JSX.Element {
  const [challenges, setChallenges] = useState<LibraryChallenge[]>([]);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [sessions, setSessions] = useState<AgentSession[]>([]);
  const [targetSession, setTargetSession] = useState("");
  const [busy, setBusy] = useState("");
  const [preview, setPreview] = useState<PreviewState | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<LibraryChallenge | null>(null);

  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [source, setSource] = useState("");
  const [category, setCategory] = useState("");
  const [flagFormat, setFlagFormat] = useState("");
  const [tags, setTags] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [jsonText, setJsonText] = useState("");
  const [ctfdBaseUrl, setCtfdBaseUrl] = useState("");
  const [ctfdChallengeId, setCtfdChallengeId] = useState("");
  const [ctfdToken, setCtfdToken] = useState("");
  const [ctfdCookie, setCtfdCookie] = useState("");
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const previewRef = useRef<HTMLDivElement | null>(null);
  const deleteRef = useRef<HTMLDivElement | null>(null);
  useModalFocus(Boolean(preview), () => setPreview(null), previewRef);
  useModalFocus(Boolean(deleteTarget), () => setDeleteTarget(null), deleteRef);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      setChallenges(await phase4AdminApi.listLibrary(query.trim(), signal));
    } catch (cause) {
      if (!signal?.aborted) setError(cause);
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [query]);

  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setTimeout(() => void load(controller.signal), 150);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [load]);

  useEffect(() => {
    const controller = new AbortController();
    agentApi.listSessions(controller.signal).then(setSessions).catch(() => undefined);
    return () => controller.abort();
  }, []);

  const selected = useMemo(() => challenges.find(item => item.id === selectedId) ?? null, [challenges, selectedId]);

  const importForm = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setMessage("");
    if (!title.trim()) {
      setError(new Error(t("library.titleRequired")));
      return;
    }
    const form = new FormData();
    form.append("title", title.trim());
    form.append("description", description);
    form.append("source", source.trim());
    form.append("category", category.trim());
    form.append("flag_format", flagFormat.trim());
    form.append("tags", tags);
    for (const file of files) form.append("files", file, file.name);
    setBusy("import");
    try {
      const result = await phase4AdminApi.importLibraryForm(form);
      setMessage(t("library.imported", { title: result.challenge.title, files: String(result.challenge.files.length) }));
      setTitle("");
      setDescription("");
      setSource("");
      setCategory("");
      setFlagFormat("");
      setTags("");
      setFiles([]);
      if (fileInputRef.current) fileInputRef.current.value = "";
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const importJson = async () => {
    setError(null);
    setMessage("");
    let parsed: Record<string, unknown>;
    try {
      parsed = JSON.parse(jsonText) as Record<string, unknown>;
    } catch {
      setError(new Error(t("common.failed")));
      return;
    }
    setBusy("json");
    try {
      const result = await phase4AdminApi.importLibraryJson({
        title: typeof parsed.title === "string" ? parsed.title : "",
        description: typeof parsed.description === "string" ? parsed.description : "",
        source: typeof parsed.source === "string" ? parsed.source : "",
        category: typeof parsed.category === "string" ? parsed.category : "",
        flag_format: typeof parsed.flag_format === "string" ? parsed.flag_format : "",
        tags: Array.isArray(parsed.tags) ? parsed.tags.filter((item): item is string => typeof item === "string") : [],
        files: Array.isArray(parsed.files)
          ? (parsed.files as Array<Record<string, unknown>>)
              .filter(file => typeof file.filename === "string" && typeof file.content_base64 === "string")
              .map(file => ({ filename: String(file.filename), content_base64: String(file.content_base64) }))
          : [],
      });
      setMessage(t("library.imported", { title: result.challenge.title, files: String(result.challenge.files.length) }));
      setJsonText("");
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const deleteChallenge = async () => {
    if (!deleteTarget) return;
    setBusy("delete");
    setError(null);
    try {
      await phase4AdminApi.deleteLibrary(deleteTarget.id);
      setMessage(t("library.deleted", { title: deleteTarget.title }));
      if (selectedId === deleteTarget.id) setSelectedId(null);
      setDeleteTarget(null);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const importCtfd = async () => {
    setError(null);
    setMessage("");
    if (!ctfdBaseUrl.trim() || !ctfdChallengeId.trim()) {
      setError(new Error(t("library.ctfdRequired")));
      return;
    }
    setBusy("ctfd");
    try {
      const challenge = await phase4AdminApi.importLibraryCTFd({
        base_url: ctfdBaseUrl.trim(),
        challenge_id: ctfdChallengeId.trim(),
        token: ctfdToken.trim() || undefined,
        cookie: ctfdCookie.trim() || undefined,
      });
      setMessage(t("library.imported", { title: challenge.title, files: String(challenge.files.length) }));
      setCtfdBaseUrl("");
      setCtfdChallengeId("");
      setCtfdToken("");
      setCtfdCookie("");
      setSelectedId(challenge.id);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  const previewFile = async (challenge: LibraryChallenge, name: string) => {
    setPreview({ challengeId: challenge.id, name, content: "", binary: false, loading: true });
    try {
      const response = await fetch(phase4AdminApi.libraryFileUrl(challenge.id, name, true));
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const text = await response.text();
      const binary = text.includes("\u0000");
      setPreview({ challengeId: challenge.id, name, content: text.slice(0, 20000), binary, loading: false });
    } catch (cause) {
      setError(cause);
      setPreview(null);
    }
  };

  const addToDraft = async (challenge: LibraryChallenge) => {
    setError(null);
    setMessage("");
    setBusy(`draft:${challenge.id}`);
    try {
      const text = statementText(challenge);
      let attachments: Array<{ id: string; name: string; original_name?: string; size: number; path: string; sha256?: string }> = [];
      if (targetSession) {
        const attached = await phase4AdminApi.attachLibraryFiles(targetSession, challenge.id);
        attachments = attached.uploads;
      }
      queueLibraryDraft({
        challengeId: challenge.id,
        title: challenge.title,
        text,
        files: challenge.files.map(file => file.name),
        sessionId: targetSession || undefined,
        attachments,
      });
      setMessage(t("library.attached", { files: String(challenge.files.length) }));
      if (targetSession) selectSession(targetSession);
      else newSession();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="page library-page" data-testid="page-contest-import">
      <PageHeader
        title={t("library.title")}
        description={t("library.description")}
        action={<Button variant="outline" size="sm" onClick={() => void load()}><RefreshCw size={14} />{t("workspace.refresh")}</Button>}
      />
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="library-message">{message}</Notice>}
      <div className="library-layout">
        <section className="panel library-list-panel">
          <div className="library-search-row">
            <label className="roles-search">
              <Search size={15} />
              <input data-testid="library-search" aria-label={t("library.search")} placeholder={t("library.search")} value={query} onChange={event => setQuery(event.target.value)} />
            </label>
            <span className="muted-copy">{t("library.count", { count: challenges.length })}</span>
          </div>
          {loading && <Notice>{t("common.loading")}</Notice>}
          {!loading && challenges.length === 0 && <Notice testId="library-empty">{query ? t("library.noMatch") : t("library.empty")}</Notice>}
          <div className="library-cards" aria-label={t("library.listAria")}>
            {challenges.map(challenge => (
              <article key={challenge.id} className={`library-card ${selectedId === challenge.id ? "selected" : ""}`} data-testid={`library-card-${challenge.id}`}>
                <button type="button" className="library-card-main" aria-pressed={selectedId === challenge.id} aria-label={t("library.cardSelectAria", { title: challenge.title })} onClick={() => setSelectedId(challenge.id)}>
                  <span className="library-card-icon"><BookOpen size={16} /></span>
                  <span>
                    <strong>{challenge.title}</strong>
                    <small>{[challenge.category, challenge.source, t("library.filesCount", { count: challenge.files.length })].filter(Boolean).join(" · ")}</small>
                    <small>{dateLabel(new Date(challenge.updated_at * 1000).toISOString())}</small>
                  </span>
                </button>
                <div className="library-card-actions">
                  <Button size="sm" data-testid={`library-add-${challenge.id}`} disabled={busy === `draft:${challenge.id}`} onClick={() => void addToDraft(challenge)}><Plus size={14} />{t("library.addToDraft")}</Button>
                  <Button size="sm" variant="ghost" aria-label={t("library.deleteAria", { title: challenge.title })} title={t("library.delete")} data-testid={`library-delete-${challenge.id}`} onClick={() => setDeleteTarget(challenge)}><Trash2 size={14} aria-hidden="true" /></Button>
                </div>
              </article>
            ))}
          </div>
          <Notice>{t("library.relation")}</Notice>
          <Notice>{t("library.bookmarkBoundary")}</Notice>
        </section>

        <section className="panel library-detail-panel">
          <h3>{t("library.listTitle")}</h3>
          <label className="workspace-select">
            <span>{t("library.attachSession")}</span>
            <select data-testid="library-session-select" value={targetSession} onChange={event => setTargetSession(event.target.value)}>
              <option value="">{t("library.draftHint")}</option>
              {sessions.map(session => <option key={session.id} value={session.id}>{session.title || session.id} · {session.agent_key}</option>)}
            </select>
          </label>
          <p className="muted-copy">{t("library.draftNoSession")}</p>
          {selected ? (
            <div className="library-detail" data-testid="library-detail">
              <header>
                <h3>{selected.title}</h3>
                <div className="library-tags">
                  {selected.category && <Badge tone="blue">{selected.category}</Badge>}
                  {selected.source && <Badge tone="neutral">{selected.source}</Badge>}
                  {selected.flag_format && <Badge tone="amber">{selected.flag_format}</Badge>}
                </div>
              </header>
              <p className="library-description">{selected.description || t("common.none")}</p>
              <h4>{t("library.materials")}</h4>
              {selected.files.length === 0 && <p className="muted-copy">{t("common.none")}</p>}
              {selected.files.map(file => (
                <div className="library-file-row" key={file.name}>
                  <span className="library-file-icon"><FileText size={14} /></span>
                  <span className="library-file-name">{file.name}</span>
                  <span className="muted-copy">{formatBytes(file.size)}</span>
                  <Button size="sm" variant="ghost" data-testid={`library-preview-${selected.id}-${file.name}`} onClick={() => void previewFile(selected, file.name)}>{t("library.filePreview")}</Button>
                  <a className="text-button" href={phase4AdminApi.libraryFileUrl(selected.id, file.name)} download><Download size={14} />{t("library.fileDownload")}</a>
                </div>
              ))}
              <div className="library-detail-actions">
                <Button size="sm" data-testid="library-add-selected" disabled={busy === `draft:${selected.id}`} onClick={() => void addToDraft(selected)}><Plus size={14} />{t("library.addToDraft")}</Button>
                <a className="text-button" data-testid="library-export-json" href={phase4AdminApi.libraryExportUrl(selected.id)} download={`${selected.id}.json`}><Download size={14} />{t("library.exportJson")}</a>
                <Button size="sm" variant="outline" onClick={() => selectSession(targetSession)}>{t("nav.conversations")}</Button>
              </div>
            </div>
          ) : (
            <p className="muted-copy">{t("library.empty")}</p>
          )}
        </section>
      </div>

      <section className="panel library-import-panel">
        <h3>{t("library.importTitle")}</h3>
        <form className="library-import-form" onSubmit={event => void importForm(event)}>
          <div className="form-grid">
            <label className="field"><span>{t("library.formTitle")}</span><input data-testid="library-title" value={title} onChange={event => setTitle(event.target.value)} maxLength={200} required /></label>
            <label className="field"><span>{t("library.formCategory")}</span><input data-testid="library-category" value={category} onChange={event => setCategory(event.target.value)} maxLength={120} /></label>
            <label className="field"><span>{t("library.formSource")}</span><input data-testid="library-source" value={source} onChange={event => setSource(event.target.value)} maxLength={300} /></label>
            <label className="field"><span>{t("library.formFlagFormat")}</span><input data-testid="library-flag-format" value={flagFormat} onChange={event => setFlagFormat(event.target.value)} maxLength={1000} /></label>
            <label className="field"><span>{t("library.formTags")}</span><input data-testid="library-tags" value={tags} onChange={event => setTags(event.target.value)} /></label>
            <label className="field"><span>{t("library.formFiles")}</span><input ref={fileInputRef} data-testid="library-files" type="file" multiple onChange={event => setFiles(Array.from(event.target.files ?? []))} /></label>
            <label className="field full-field"><span>{t("library.formDescription")}</span><textarea data-testid="library-description" rows={5} value={description} onChange={event => setDescription(event.target.value)} /></label>
          </div>
          <Button type="submit" data-testid="library-import" disabled={busy === "import"}>{busy === "import" ? t("library.importing") : t("library.import")}</Button>
        </form>
        <div className="library-json">
          <label className="field">
            <span>{t("library.importJson")}</span>
            <textarea data-testid="library-json-input" className="mono-textarea" rows={4} value={jsonText} onChange={event => setJsonText(event.target.value)} />
            <small>{t("library.importJsonHint")}</small>
          </label>
          <Button variant="outline" data-testid="library-json-import" disabled={busy === "json" || jsonText.trim().length === 0} onClick={() => void importJson()}>{t("library.importJson")}</Button>
        </div>
        <div className="library-ctfd" data-testid="library-ctfd-section">
          <h4>{t("library.ctfdTitle")}</h4>
          <p className="muted-copy">{t("library.ctfdHint")}</p>
          <div className="form-grid">
            <label className="field"><span>{t("library.ctfdBaseUrl")}</span><input data-testid="library-ctfd-base-url" value={ctfdBaseUrl} onChange={event => setCtfdBaseUrl(event.target.value)} placeholder="https://ctfd.example" /></label>
            <label className="field"><span>{t("library.ctfdChallengeId")}</span><input data-testid="library-ctfd-challenge-id" value={ctfdChallengeId} onChange={event => setCtfdChallengeId(event.target.value)} /></label>
            <label className="field"><span>{t("library.ctfdToken")}</span><input data-testid="library-ctfd-token" type="password" autoComplete="off" value={ctfdToken} onChange={event => setCtfdToken(event.target.value)} /></label>
            <label className="field"><span>{t("library.ctfdCookie")}</span><input data-testid="library-ctfd-cookie" type="password" autoComplete="off" value={ctfdCookie} onChange={event => setCtfdCookie(event.target.value)} /></label>
          </div>
          <Button data-testid="library-ctfd-import" disabled={busy === "ctfd"} onClick={() => void importCtfd()}>{busy === "ctfd" ? t("library.importing") : t("library.ctfdImport")}</Button>
        </div>
      </section>

      {preview && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("library.previewDialogAria", { name: preview.name })} data-testid="library-preview-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("library.close")} onClick={() => setPreview(null)} />
          <div className="dialog workspace-editor-dialog" ref={previewRef} tabIndex={-1}>
            <div className="dialog-heading">
              <h2>{preview.name}</h2>
              <Button variant="ghost" size="icon-sm" aria-label={t("library.close")} title={t("library.close")} onClick={() => setPreview(null)}><X size={16} /></Button>
            </div>
            {preview.loading ? <Notice>{t("common.loading")}</Notice> : preview.binary ? <Notice>{t("workspace.binary")}</Notice> : <pre className="legal-text" tabIndex={0}>{preview.content}</pre>}
          </div>
        </div>
      )}
      {deleteTarget && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("library.deleteDialogAria")} data-testid="library-delete-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={() => setDeleteTarget(null)} />
          <div className="dialog" ref={deleteRef} tabIndex={-1}>
            <div className="dialog-heading"><h2>{t("library.delete")}</h2></div>
            <p>{t("library.deleteConfirm", { title: deleteTarget.title })}</p>
            <div className="dialog-actions">
              <Button size="sm" variant="outline" onClick={() => setDeleteTarget(null)}>{t("common.cancel")}</Button>
              <Button size="sm" variant="destructive" data-testid="library-delete-confirm" disabled={busy === "delete"} onClick={() => void deleteChallenge()}>{t("library.delete")}</Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
