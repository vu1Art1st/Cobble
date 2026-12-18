import { Download, Search } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, PageHeader, shortId } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";
import { COMPATIBILITY_PATH } from "@/lib/workbench/http";
import type { WorkbenchData } from "@/lib/workbench-types";

export function EvidenceBrowser({ data, selectedId, selectEvidence }: { data: WorkbenchData; selectedId: string; selectEvidence: (id: string) => void; selectSession: (id: string) => void }) {
  const [q, setQ] = useState("");
  const [type, setType] = useState("all");
  const rows = data.evidence.filter(e => (type === "all" || e.type === type) && `${e.title} ${e.summary} ${e.locator}`.toLowerCase().includes(q.toLowerCase()));
  const e = data.evidence.find(x => x.id === selectedId) ?? rows[0];
  const typeLabel = (value: string) => value === "observation" ? t("evidence.type.observation") : value === "candidate" ? t("evidence.type.candidate") : t("evidence.type.artifact");
  return (
    <div className="page">
      <PageHeader testId="page-evidence" title={t("evidence.title")} description={t("evidence.description")} />
      <div className="evidence-layout">
        <aside className="evidence-list">
          <div className="evidence-filters">
            <div className="filter-search"><Search size={15} /><input data-testid="evidence-search" aria-label={t("evidence.searchAria")} placeholder={t("evidence.searchPlaceholder")} value={q} onChange={x => setQ(x.target.value)} /></div>
            <select data-testid="evidence-filter" aria-label={t("evidence.filterAria")} value={type} onChange={x => setType(x.target.value)}>
              <option value="all">{t("evidence.allTypes")}</option>
              <option value="observation">{t("evidence.type.observation")}</option>
              <option value="artifact">{t("evidence.type.artifact")}</option>
              <option value="candidate">{t("evidence.type.candidate")}</option>
            </select>
          </div>
          {rows.map(x => (
            <button key={x.id} data-testid={`evidence-row-${x.id}`} className={e?.id === x.id ? "selected" : ""} onClick={() => selectEvidence(x.id)}>
              <span className="evidence-item-top"><code>{shortId(x.id)}</code><Badge tone={x.confidence === "observed" ? "green" : "amber"}>{enumLabel(x.confidence)}</Badge></span>
              <strong>{x.title}</strong><p>{x.summary}</p><small>{t("evidence.itemMeta", { source: x.source, time: x.createdAt })}</small>
            </button>
          ))}
          {rows.length === 0 && <Empty title={t("evidence.noMatch")} detail={t("evidence.noMatchDetail")} />}
        </aside>
        <section className="evidence-detail" data-testid="evidence-detail">
          {e ? (
            <>
              <header>
                <div><span className="eyebrow">{t("evidence.detailMeta", { id: shortId(e.id), type: typeLabel(e.type) })}</span><h2>{e.title}</h2><p>{e.locator}</p></div>
                <a href={`${COMPATIBILITY_PATH}/artifacts/${e.artifactId}/content?case_id=${encodeURIComponent(e.caseId)}`} download={e.artifactId}><Button data-testid="evidence-download" size="icon-sm" variant="outline" aria-label={t("evidence.downloadAria")}><Download size={15} /></Button></a>
              </header>
              <div className="derived-summary"><span>{t("evidence.derivedSummary")}</span><p>{e.summary}</p></div>
              <div className="raw-evidence">
                <div><span>{t("evidence.originalContent")}</span><Badge>{t("evidence.readOnly")}</Badge></div>
                {e.contentError !== undefined && e.contentError !== null ? <ErrorNotice error={e.contentError} /> : <pre data-testid="evidence-content">{e.content}</pre>}
              </div>
              <footer><span>{t("evidence.artifact")}<code>{e.artifactId}</code></span><span>{t("evidence.case")}<code>{e.caseId}</code></span><small>{t("evidence.relationsNotProjected")}</small></footer>
            </>
          ) : <Empty title={t("evidence.select")} detail={t("evidence.selectDetail")} />}
        </section>
      </div>
    </div>
  );
}
