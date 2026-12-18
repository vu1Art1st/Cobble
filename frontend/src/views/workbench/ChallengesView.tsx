import { FileUp, FlaskConical, Send, Search, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, Notice, PageHeader, Status } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";
import type { ChallengeImportRequest, BundleFileRequest, ChallengeReopenResponse } from "@/lib/workbench/contracts";
import type { CandidateFlag, FlagLedger, FlagSubmission, WorkbenchData } from "@/lib/workbench-types";

interface Props {
  data: WorkbenchData; selectSession: (id: string) => void; newSession: (id: string) => void;
  importBundle: (request: ChallengeImportRequest, idempotencyKey: string) => Promise<{ challenge: { id: string }; case_id: string; attachment_ids: string[] }>;
  getFlagLedger: (challengeId: string, signal?: AbortSignal) => Promise<FlagLedger>;
  createCandidate: (challengeId: string, request: { source_fact_id: number; flag: string; body: string }, idempotencyKey: string) => Promise<CandidateFlag>;
  groundCandidate: (challengeId: string, candidateId: number, idempotencyKey: string) => Promise<{ grounded: boolean; status: string; candidate: CandidateFlag }>;
  rejectCandidate: (challengeId: string, candidateId: number, reason: string, idempotencyKey: string) => Promise<CandidateFlag>;
  submitFlag: (challengeId: string, candidateId: number, idempotencyKey: string) => Promise<FlagSubmission>;
  reopenChallenge: (challengeId: string, reason: string, source: string, expectedRevision: number, idempotencyKey: string) => Promise<ChallengeReopenResponse>;
  reload: () => Promise<void>;
}
/** Read one file as the base64 the import route takes. */
const readFile = (file: File) => new Promise<BundleFileRequest>((resolve, reject) => {
  const reader = new FileReader();
  reader.onerror = () => reject(new Error(t("challenges.readFileFailed", { name: file.name })));
  reader.onload = () => { const text = typeof reader.result === "string" ? reader.result : ""; resolve({ filename: file.name, mime_type: file.type || "application/octet-stream", content_base64: text.slice(text.indexOf(",") + 1) }); };
  reader.readAsDataURL(file);
});
/** Core's verdict for a candidate is the only thing that makes it submittable. */
const groundedStatuses = new Set(["grounded_direct", "verified_replay", "grounded_literal"]);

/**
 * Challenges: the durable Project/Challenge facts, the real bundle import route,
 * and core's flag ledger - now a write path.
 *
 * Every flag write is a real core operation, made under one Idempotency-Key per
 * operator intent. The screen never decides an outcome: grounding, rejection and
 * the platform's verdict all come back from core and are rendered as returned.
 */
export function ChallengesView(p: Props) {
  const data = p.data;
  const [q, setQ] = useState("");
  const [env, setEnv] = useState("production");
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [done, setDone] = useState("");
  const [title, setTitle] = useState("");
  const [caseName, setCaseName] = useState("");
  const [category, setCategory] = useState("");
  const [score, setScore] = useState("0");
  const [flagFormat, setFlagFormat] = useState("");
  const [projectId, setProjectId] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [ledgerId, setLedgerId] = useState("");
  const [ledger, setLedger] = useState<FlagLedger | null>(null);
  const [ledgerError, setLedgerError] = useState<unknown>(null);
  // Phase 4A write state. Each pending operation owns one key; a retry reuses it.
  const [sourceFact, setSourceFact] = useState("");
  const [flagDraft, setFlagDraft] = useState("");
  const [bodyDraft, setBodyDraft] = useState("");
  const [writeKey, setWriteKey] = useState("");
  const [writeBusy, setWriteBusy] = useState(false);
  const [writeError, setWriteError] = useState<unknown>(null);
  const [writeDone, setWriteDone] = useState("");
  const [rejectFor, setRejectFor] = useState<number | null>(null);
  const [rejectReason, setRejectReason] = useState("");
  const [submission, setSubmission] = useState<FlagSubmission | null>(null);
  const [reopenId, setReopenId] = useState("");
  const [reopenReason, setReopenReason] = useState("");
  const [reopenSource, setReopenSource] = useState("operator");
  const [reopenKey, setReopenKey] = useState("");
  const [reopenBusy, setReopenBusy] = useState(false);
  const [reopenError, setReopenError] = useState<unknown>(null);
  const [reopenDone, setReopenDone] = useState("");
  const rows = data.challenges.filter(c => c.environment === env && `${c.title} ${c.source} ${c.project} ${c.category}`.toLowerCase().includes(q.toLowerCase()));
  const project = data.projects.find(item => item.id === (projectId || (data.projects[0]?.id ?? "")));
  const activeChallenge = data.challenges.find(c => c.id === ledgerId) ?? null;
  const submit = async () => {
    setError(null); setDone("");
    if (!project) { setError(t("challenges.requiredProject")); return; }
    if (!title.trim() || !caseName.trim()) { setError(t("challenges.requiredTitleCase")); return; }
    setBusy(true);
    try {
      // Files are read for this one intent; the key is minted once for it.
      const encoded = await Promise.all(files.map(readFile));
      const result = await p.importBundle({ project_id: project.id, case_name: caseName.trim(), title: title.trim(), category: category.trim(), score: Number(score) || 0, flag_format: flagFormat.trim(), files: encoded }, crypto.randomUUID());
      setDone(t("challenges.imported", { challenge: result.challenge.id, attachments: result.attachment_ids.length, caseId: result.case_id }));
      setOpen(false); setTitle(""); setCaseName(""); setCategory(""); setScore("0"); setFlagFormat(""); setFiles([]); await p.reload();
    } catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  const openLedger = async (id: string) => {
    setLedgerId(id); setLedger(null); setLedgerError(null);
    setWriteError(null); setWriteDone(""); setRejectFor(null); setSubmission(null);
    try { setLedger(await p.getFlagLedger(id)); } catch (cause) { setLedgerError(cause); }
  };
  /** Refresh the ledger after a write so the screen shows core's row, not ours. */
  const refreshLedger = async (id: string) => {
    try { setLedger(await p.getFlagLedger(id)); } catch (cause) { setLedgerError(cause); }
    await p.reload();
  };
  /**
   * One write intent. The key is minted before the call and reused by a retry, so
   * a transport failure replays rather than creating a second fact.
   */
  const write = async (operation: (key: string) => Promise<string>) => {
    setWriteError(null); setWriteDone(""); setSubmission(null);
    const key = writeKey || crypto.randomUUID();
    setWriteKey(key); setWriteBusy(true);
    try { const message = await operation(key); setWriteKey(""); setWriteDone(message); await refreshLedger(ledgerId); }
    catch (cause) { setWriteError(cause); }
    finally { setWriteBusy(false); }
  };
  const recordCandidate = () => void write(async key => {
    const fact = Number(sourceFact);
    if (!Number.isInteger(fact) || fact <= 0) throw new Error(t("challenges.sourceFactRequired"));
    if (!flagDraft.trim()) throw new Error(t("challenges.flagRequired"));
    const candidate = await p.createCandidate(ledgerId, { source_fact_id: fact, flag: flagDraft.trim(), body: bodyDraft.trim() }, key);
    setFlagDraft(""); setBodyDraft(""); setSourceFact("");
    return t("challenges.candidateRecorded", { id: candidate.id, status: enumLabel(candidate.status) });
  });
  const ground = (candidate: CandidateFlag) => void write(async key => {
    const result = await p.groundCandidate(ledgerId, candidate.id, key);
    return t("challenges.groundResult", { status: enumLabel(result.status), grounded: String(result.grounded) });
  });
  const reject = () => void write(async key => {
    if (rejectFor === null) throw new Error(t("challenges.chooseRejectCandidate"));
    const candidate = await p.rejectCandidate(ledgerId, rejectFor, rejectReason.trim(), key);
    setRejectFor(null); setRejectReason("");
    return t("challenges.candidateRejected", { id: candidate.id, status: enumLabel(candidate.status) });
  });
  const submitToPlatform = (candidate: CandidateFlag) => void write(async key => {
    const row = await p.submitFlag(ledgerId, candidate.id, key);
    setSubmission(row);
    return t("challenges.platformAnswered", { id: candidate.id, status: enumLabel(row.status), score: row.score });
  });
  const confirmReopen = async () => {
    const target = data.challenges.find(item => item.id === reopenId);
    if (!target) return;
    if (!reopenReason.trim()) { setReopenError(new Error(t("challenges.reopenReasonRequired"))); return; }
    setReopenError(null); setReopenDone("");
    const key = reopenKey || crypto.randomUUID();
    setReopenKey(key); setReopenBusy(true);
    try {
      const result = await p.reopenChallenge(target.id, reopenReason.trim(), reopenSource.trim() || "operator", target.revision, key);
      setReopenKey(""); setReopenDone(t("challenges.reopenDone", { reopened: String(result.reopened), factId: result.feedback_fact_id }));
      setReopenId(""); setReopenReason("");
      await p.reload();
    } catch (cause) { setReopenError(cause); }
    finally { setReopenBusy(false); }
  };
  return (
    <div className="page">
      <PageHeader testId="page-challenges" title={t("challenges.title")} description={t("challenges.description")} action={<Button data-testid="challenge-import-toggle" onClick={() => setOpen(!open)}><FileUp size={15} />{t("challenges.import")}</Button>} />
      <Notice>{t("challenges.notice")}</Notice>
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {done && <Notice>{done}</Notice>}
      {open && (
        <section className="panel" data-testid="challenge-import-panel">
          <h3>{t("challenges.importTitle")}</h3><p>{t("challenges.importDescription")}</p>
          <div className="form-grid">
            <label>{t("challenges.field.project")}<select data-testid="import-project" aria-label={t("challenges.importField.projectAria")} value={project?.id ?? ""} onChange={e => setProjectId(e.target.value)}>{data.projects.map(item => <option key={item.id} value={item.id}>{t("challenges.projectOption", { name: item.name, environment: enumLabel(item.environment) })}</option>)}</select></label>
            <label>{t("challenges.field.caseName")}<input data-testid="import-case-name" aria-label={t("challenges.field.caseName")} value={caseName} onChange={e => setCaseName(e.target.value)} placeholder={t("challenges.field.caseNamePlaceholder")} /></label>
            <label>{t("challenges.field.title")}<input data-testid="import-title" aria-label={t("challenges.field.title")} value={title} onChange={e => setTitle(e.target.value)} /></label>
            <label>{t("challenges.field.category")}<input data-testid="import-category" aria-label={t("challenges.field.category")} value={category} onChange={e => setCategory(e.target.value)} placeholder={t("challenges.field.categoryPlaceholder")} /></label>
            <label>{t("challenges.field.score")}<input data-testid="import-score" aria-label={t("challenges.field.score")} type="number" min={0} value={score} onChange={e => setScore(e.target.value)} /></label>
            <label>{t("challenges.field.flagFormat")}<input data-testid="import-flag-format" aria-label={t("challenges.field.flagFormat")} value={flagFormat} onChange={e => setFlagFormat(e.target.value)} placeholder={t("challenges.field.flagFormatPlaceholder")} /></label>
            <label>{t("challenges.field.attachments")}<input data-testid="import-files" aria-label={t("challenges.field.attachments")} type="file" multiple onChange={e => setFiles(Array.from(e.target.files ?? []))} /></label>
          </div>
          <div className="panel-actions">
            <Button data-testid="import-submit" disabled={busy || !data.projects.length} onClick={() => void submit()}>{busy ? t("challenges.importing") : t("challenges.importSubmit")}</Button>
            <Button data-testid="import-cancel" variant="ghost" onClick={() => setOpen(false)}>{t("common.cancel")}</Button>
          </div>
          {!data.projects.length && <ErrorNotice error={t("challenges.noProject")} />}
        </section>
      )}
      <div className="table-toolbar">
        <div className="filter-search"><Search size={16} /><input data-testid="challenge-search" aria-label={t("challenges.searchAria")} placeholder={t("challenges.searchPlaceholder")} value={q} onChange={e => setQ(e.target.value)} /></div>
        <select data-testid="challenge-env-filter" aria-label={t("challenges.filterEnvironmentAria")} value={env} onChange={e => setEnv(e.target.value)}>
          <option value="production">{t("challenges.env.production")}</option>
          <option value="test">{t("challenges.env.test")}</option>
        </select>
      </div>
      <div className="challenge-list">
        {rows.map(c => (
          <article className="challenge-row" key={c.id} data-testid={`challenge-row-${c.id}`}>
            <div className="challenge-main">
              <div className="challenge-title-line"><h2>{c.title}</h2><Status value={c.status} /></div>
              <p>{t("challenges.challengeMeta", { source: c.source, id: c.id })}</p>
              <div className="challenge-tags"><span>{c.project}</span><span>{c.category || t("challenges.uncategorized")}</span><span>{c.points === null ? t("challenges.scoreNotProjected") : t("challenges.points", { points: c.points })}</span><code>{c.flagFormat || t("challenges.noFlagFormat")}</code><span>{t("challenges.attachmentsCount", { count: c.attachments ?? 0 })}</span></div>
            </div>
            <div className="challenge-submission"><span>{t("challenges.latestSubmission")}</span><strong>{c.submission}</strong><small>{t("challenges.linkedCases", { count: c.caseIds.length })}</small></div>
            <div className="challenge-actions">
              <Button data-testid={`challenge-ledger-open-${c.id}`} size="sm" variant="ghost" onClick={() => void openLedger(c.id)}><FlaskConical size={14} />{t("challenges.ledger")}</Button>
              <Button data-testid={`challenge-submit-open-${c.id}`} size="icon-sm" variant="ghost" aria-label={t("challenges.submitFlagAria", { title: c.title })} title={c.externalId ? t("challenges.submitOpenTitle") : t("challenges.submitNoExternalId")} onClick={() => void openLedger(c.id)}><Send size={15} /></Button>
              {c.status === "solved" && <Button data-testid={`challenge-reopen-open-${c.id}`} size="sm" variant="outline" aria-label={t("challenges.reopenAria", { title: c.title })} onClick={() => { setReopenId(c.id); setReopenReason(""); setReopenSource("operator"); setReopenKey(""); setReopenError(null); setReopenDone(""); }}>{t("challenges.reopen")}</Button>}
            </div>
          </article>
        ))}
        {rows.length === 0 && <Empty title={t("challenges.noChallenges")} detail={t("challenges.noChallengesDetail")} />}
      </div>
      {ledgerId && (
        <section className="panel" data-testid="challenge-ledger">
          <h3>{t("challenges.ledgerTitle")} <code>{ledgerId}</code></h3>
          {ledgerError !== null && <ErrorNotice error={ledgerError} />}
          {writeError !== null && <ErrorNotice error={writeError} dismiss={() => setWriteError(null)} />}
          {writeDone && <Notice tone="success">{writeDone}</Notice>}
          {submission && <Notice tone={submission.status === "accepted" ? "success" : "error"}><strong>{t("challenges.submissionRecorded", { id: submission.id })}</strong> {t("challenges.submissionAnswered", { flag: submission.flag, status: enumLabel(submission.status), score: submission.score })}</Notice>}
          {activeChallenge && !activeChallenge.externalId && <Notice>{t("challenges.noExternalIdNotice")}</Notice>}
          {ledger && (
            <>
              <h4>{t("challenges.recordCandidate")}</h4>
              <p className="muted-copy">{t("challenges.recordCandidateHint")}</p>
              <div className="form-grid">
                <label>{t("challenges.field.sourceFactId")}<input data-testid="ledger-source-fact" aria-label={t("challenges.field.sourceFactId")} type="number" min={1} value={sourceFact} onChange={e => setSourceFact(e.target.value)} placeholder={t("challenges.field.factIdPlaceholder")} /></label>
                <label>{t("challenges.field.flagLiteral")}<input data-testid="ledger-flag" aria-label={t("challenges.field.flagLiteral")} value={flagDraft} onChange={e => setFlagDraft(e.target.value)} placeholder={activeChallenge?.flagFormat || "flag{...}"} /></label>
                <label>{t("challenges.field.note")}<input data-testid="ledger-body" aria-label={t("challenges.field.note")} value={bodyDraft} onChange={e => setBodyDraft(e.target.value)} placeholder={t("challenges.field.notePlaceholder")} /></label>
              </div>
              <div className="panel-actions"><Button data-testid="ledger-record" disabled={writeBusy} onClick={() => void recordCandidate()}>{writeBusy ? t("challenges.writing") : t("challenges.recordCandidateSubmit")}</Button></div>
              <h4>{t("challenges.candidates")} <Badge>{ledger.candidates.length}</Badge></h4>
              {ledger.candidates.length === 0 ? <p>{t("challenges.noCandidates")}</p> : (
                <table className="data-table"><thead><tr><th>{t("challenges.col.flag")}</th><th>{t("challenges.col.status")}</th><th>{t("challenges.col.direct")}</th><th>{t("challenges.col.derivations")}</th><th>{t("challenges.col.sourceFact")}</th><th>{t("challenges.col.actions")}</th></tr></thead>
                  <tbody>
                    {ledger.candidates.map(c => {
                      const grounded = groundedStatuses.has(c.status);
                      return (
                        <tr key={c.id} data-testid={`candidate-row-${c.id}`}>
                          <td><code>{c.flag}</code><span className="table-secondary">{c.body}</span></td>
                          <td><Status value={c.status} /></td>
                          <td>{c.directVerified ? t("challenges.verifiedInCore") : t("challenges.notDirectlyVerified")}</td>
                          <td>{c.derivations.length === 0 ? t("common.none") : c.derivations.map(d => `${enumLabel(d.relation)} (${d.confidence})`).join(", ")}</td>
                          <td>{c.sourceFactId}</td>
                          <td className="row-actions">
                            <Button data-testid={`candidate-ground-${c.id}`} size="sm" variant="ghost" disabled={writeBusy || c.status === "rejected"} title={c.status === "rejected" ? t("challenges.alreadyRejected") : undefined} onClick={() => ground(c)}><ShieldCheck size={14} />{t("challenges.ground")}</Button>
                            <Button data-testid={`candidate-reject-${c.id}`} size="sm" variant="ghost" disabled={writeBusy || c.status === "rejected"} title={c.status === "rejected" ? t("challenges.alreadyRejected") : undefined} onClick={() => { setRejectFor(c.id); setRejectReason(""); }}>{t("challenges.reject")}</Button>
                            <Button data-testid={`candidate-submit-${c.id}`} size="sm" variant="ghost" disabled={writeBusy || !grounded} title={grounded ? t("challenges.submitGroundedTitle") : t("challenges.groundFirstTitle")} onClick={() => void submitToPlatform(c)}><Send size={14} />{t("challenges.submit")}</Button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
              {rejectFor !== null && (
                <div className="panel" data-testid="candidate-reject-panel">
                  <h4>{t("challenges.rejectCandidateTitle", { id: rejectFor })}</h4>
                  <p className="muted-copy">{t("challenges.rejectExplanation")}</p>
                  <div className="form-grid"><label>{t("challenges.field.rejectReason")}<input data-testid="reject-reason" aria-label={t("challenges.field.rejectReason")} value={rejectReason} onChange={e => setRejectReason(e.target.value)} placeholder={t("challenges.rejectReasonPlaceholder")} /></label></div>
                  <div className="panel-actions"><Button data-testid="reject-confirm" disabled={writeBusy} onClick={() => void reject()}>{t("challenges.confirmReject")}</Button><Button data-testid="reject-cancel" variant="ghost" onClick={() => setRejectFor(null)}>{t("common.cancel")}</Button></div>
                </div>
              )}
              <h4>{t("challenges.submissions")} <Badge>{ledger.submissions.length}</Badge></h4>
              {ledger.submissions.length === 0 ? <p>{t("challenges.noSubmissions")}</p> : (
                <table className="data-table"><thead><tr><th>{t("challenges.col.flag")}</th><th>{t("challenges.col.status")}</th><th>{t("challenges.col.score")}</th></tr></thead>
                  <tbody>{ledger.submissions.map(row => <tr key={row.id}><td><code>{row.flag}</code></td><td><Status value={row.status} /></td><td>{row.score}</td></tr>)}</tbody>
                </table>
              )}
            </>
          )}
        </section>
      )}
      {(reopenId || reopenDone) && (
        <section className="panel" data-testid="challenge-reopen-panel">
          {reopenId && (
            <>
              <h3>{t("challenges.reopenTitle")}</h3>
              <p className="muted-copy">{t("challenges.reopenDescription")}</p>
              <div className="form-grid">
                <label>{t("challenges.field.reopenReason")}<input data-testid="reopen-reason" aria-label={t("challenges.field.reopenReason")} value={reopenReason} onChange={e => { setReopenReason(e.target.value); setReopenKey(""); }} placeholder={t("challenges.reopenReasonPlaceholder")} /></label>
                <label>{t("challenges.field.reopenSource")}<input data-testid="reopen-source" aria-label={t("challenges.field.reopenSource")} value={reopenSource} onChange={e => { setReopenSource(e.target.value); setReopenKey(""); }} placeholder={t("challenges.reopenSourcePlaceholder")} /></label>
              </div>
              <div className="panel-actions">
                <Button data-testid="reopen-confirm" disabled={reopenBusy} onClick={() => void confirmReopen()}>{t("challenges.reopenConfirm")}</Button>
                <Button data-testid="reopen-cancel" variant="ghost" onClick={() => { setReopenId(""); setReopenError(null); setReopenKey(""); }}>{t("common.cancel")}</Button>
              </div>
            </>
          )}
          {reopenError !== null && <ErrorNotice error={reopenError} />}
          {reopenDone && <Notice tone="success">{reopenDone}</Notice>}
        </section>
      )}
    </div>
  );
}
