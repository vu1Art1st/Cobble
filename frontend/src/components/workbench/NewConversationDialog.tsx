import { X } from "lucide-react";
import { useRef, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Field, Notice } from "@/components/workbench/Primitives";
import { useModalFocus } from "@/components/workbench/useModalFocus";
import { newIdempotencyKey } from "@/lib/workbench/http";
import { t } from "@/i18n";
import type { CaseSummary, Challenge, Project } from "@/lib/workbench-types";

interface Props {
  open: boolean; cases: CaseSummary[]; challenges: Challenge[]; projects: Project[]; activeProjectId: string;
  onClose: () => void; onCreate: (caseId: string, goal: string, idempotencyKey: string) => Promise<{ id: string }>;
}

/**
 * "New conversation" creates a Task, not a Session.
 *
 * A Session is bound by the runtime on the first turn (contract §15.5): there is
 * no route that creates an empty one, and there will not be. The dialog therefore
 * asks for the two things a Task needs - the Case it belongs to and its goal - and
 * says plainly when the Session appears. It never pretends a Session exists.
 */
export function NewConversationDialog({ open, cases, challenges, projects, activeProjectId, onClose, onCreate }: Props) {
  const scoped = cases.filter(item => !activeProjectId || item.projectId === activeProjectId);
  const [caseId, setCaseId] = useState("");
  const [goal, setGoal] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  // The key belongs to this intent: it survives a retry of the same submission and
  // is rotated only when the operator changes what is being created.
  const [key, setKey] = useState(newIdempotencyKey);
  const dialogRef = useRef<HTMLFormElement | null>(null);
  useModalFocus(open, onClose, dialogRef);
  if (!open) return null;
  const selected = scoped.find(item => item.id === caseId) ?? scoped[0];
  const label = (item: CaseSummary) => {
    const challenge = challenges.find(value => value.id === item.challengeId);
    const project = projects.find(value => value.id === item.projectId);
    return t("dialog.caseOption", { name: item.name, challenge: challenge?.title ?? item.challengeId, project: project?.name ?? item.projectId });
  };
  const submit = async () => {
    if (!selected || !goal.trim()) return;
    setBusy(true); setError(null);
    try { await onCreate(selected.id, goal.trim(), key); setGoal(""); setCaseId(""); setKey(newIdempotencyKey()); onClose(); }
    catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  return (
    <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("dialog.newConversationAria")} data-testid="new-conversation-dialog">
      <button className="drawer-scrim" aria-label={t("dialog.cancelNewConversation")} onClick={onClose} />
      <form className="dialog" ref={dialogRef} tabIndex={-1} onSubmit={event => { event.preventDefault(); void submit(); }}>
        <div className="dialog-heading"><div><h2>{t("dialog.newConversation")}</h2><p>{t("dialog.newConversationDescription")}</p></div><Button type="button" variant="ghost" size="icon-sm" aria-label={t("common.close")} onClick={onClose}><X size={17} /></Button></div>
        {scoped.length === 0 ? <ErrorNotice error={t("dialog.noCase")} /> : (
          <>
            <Field label={t("dialog.case")}><select data-testid="dialog-case" aria-label={t("dialog.conversationCase")} value={selected?.id ?? ""} onChange={event => { setCaseId(event.target.value); setKey(newIdempotencyKey()); }}>{scoped.map(item => <option key={item.id} value={item.id}>{label(item)}</option>)}</select></Field>
            <Field label={t("dialog.goal")} hint={t("dialog.goalHint")}><input data-testid="dialog-goal" aria-label={t("dialog.conversationGoal")} required value={goal} onChange={event => { setGoal(event.target.value); setKey(newIdempotencyKey()); }} placeholder={t("dialog.goalPlaceholder")} /></Field>
          </>
        )}
        {error !== null && <ErrorNotice error={error} />}
        <div className="dialog-actions"><Button data-testid="dialog-cancel" type="button" variant="outline" onClick={onClose}>{t("common.cancel")}</Button><Button data-testid="dialog-create" type="submit" disabled={busy || !selected || !goal.trim()}>{busy ? t("dialog.creating") : t("dialog.createTask")}</Button></div>
      </form>
    </div>
  );
}
