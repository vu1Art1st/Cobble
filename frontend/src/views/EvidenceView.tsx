import { FileSearch, Fingerprint, Link2, Loader2, Search, X } from "lucide-react";
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";

import { ArtifactViewer } from "@/components/evidence/ArtifactViewer";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { listEvidence, searchEvidence } from "@/lib/api";
import { formatTime, shortenHash } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";

export function EvidenceView(): JSX.Element {
  const [queryText, setQueryText] = useState("");
  const caseId = useWorkspaceStore((state) => state.selectedCaseId);
  const selectedEvidenceId = useWorkspaceStore((state) => state.selectedEvidenceId);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const evidence = useQuery({
    queryKey: ["evidence", caseId],
    queryFn: () => listEvidence(caseId ?? ""),
    enabled: caseId !== null,
  });
  const search = useMutation({
    mutationFn: (query: string) => searchEvidence(caseId ?? "", query),
  });

  const selected = evidence.data?.evidence.find((item) => item.id === selectedEvidenceId) ?? null;

  if (caseId === null) {
    return (
      <EmptyState
        icon={FileSearch}
        title="未选择题目"
        description="选择题目后查看证据。"
      />
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <FileSearch className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">Flag 证据</span>
        <StatusPill tone="neutral">{evidence.data?.evidence.length ?? 0} 条</StatusPill>
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-1 overflow-hidden lg:grid-cols-[360px_minmax(0,1fr)]">
        <section className="thin-scrollbar min-h-0 overflow-auto border-b border-border p-3 lg:border-b-0 lg:border-r">
          <form
            className="mb-2 flex items-center gap-1"
            onSubmit={(event) => {
              event.preventDefault();
              if (queryText.trim().length > 0) {
                search.mutate(queryText.trim());
              }
            }}
          >
            <div className="flex min-w-0 flex-1 items-center gap-1 rounded-md border border-border bg-card px-2">
              <Search className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              <input
                className="h-8 min-w-0 flex-1 bg-transparent text-xs outline-none"
                value={queryText}
                placeholder="搜索类名、函数、URL 或证据文本"
                aria-label="证据全文检索"
                onChange={(event) => setQueryText(event.target.value)}
              />
            </div>
            <Button
              type="submit"
              size="icon-sm"
              variant="outline"
              disabled={queryText.trim().length === 0 || search.isPending}
              aria-label="执行证据检索"
              title="执行证据检索"
            >
              {search.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Search className="h-3.5 w-3.5" />
              )}
            </Button>
            {search.data || search.error ? (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="清除证据检索"
                title="清除证据检索"
                onClick={() => {
                  search.reset();
                  setQueryText("");
                }}
              >
                <X className="h-3.5 w-3.5" />
              </Button>
            ) : null}
          </form>
          {search.error ? (
            <p className="mb-2 text-xs text-destructive">{search.error.message}</p>
          ) : null}
          {search.data ? (
            <div className="mb-3 space-y-2">
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span className="font-medium text-foreground">检索结果</span>
                <span>{search.data.results.length} 条</span>
              </div>
              {search.data.results.length === 0 ? (
                <p className="rounded-md border border-dashed border-border px-3 py-3 text-xs text-muted-foreground">
                  当前题目没有匹配文本。
                </p>
              ) : (
                search.data.results.map((result) => (
                  <button
                    key={result.chunk_id}
                    type="button"
                    disabled={result.evidence_id === null}
                    className="w-full rounded-md border border-border bg-card p-2 text-left transition-colors hover:bg-accent disabled:cursor-default disabled:opacity-80"
                    onClick={() => {
                      if (result.evidence_id !== null) {
                        selectEvidence(result.evidence_id);
                      }
                    }}
                  >
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate text-xs">
                        {result.locator}
                      </span>
                      <span className="font-mono text-xs text-muted-foreground">
                        {Math.abs(result.rank) < 0.0005
                          ? "0.000"
                          : result.rank.toFixed(3)}
                      </span>
                    </div>
                    <p className="mt-1 line-clamp-4 whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-muted-foreground">
                      {result.snippet}
                    </p>
                  </button>
                ))
              )}
            </div>
          ) : null}
          {evidence.isLoading ? (
            <p className="text-xs text-muted-foreground">读取证据...</p>
          ) : evidence.isError ? (
            <p className="text-xs text-destructive">{evidence.error.message}</p>
          ) : evidence.data?.evidence.length ? (
            <div className="flex flex-col gap-2">
              {evidence.data.evidence.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => selectEvidence(item.id)}
                  className={cn(
                    "rounded-lg border p-3 text-left transition-colors",
                    item.id === selectedEvidenceId
                      ? "border-primary/60 bg-primary/10"
                      : "border-border bg-card hover:bg-accent",
                  )}
                >
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-mono text-xs">{item.id}</span>
                    <StatusPill tone={item.confidence === "observed" ? "success" : item.confidence === "inferred" ? "warning" : "neutral"}>
                      {confidenceLabel(item.confidence)}
                    </StatusPill>
                  </div>
                  <div className="mt-2 truncate text-xs text-muted-foreground">{item.locator}</div>
                  <div className="mt-2 flex items-center gap-2 text-xs text-muted-foreground">
                    <Link2 className="h-3 w-3" />
                    <span className="truncate font-mono">{shortenHash(item.artifact_id, 16)}</span>
                  </div>
                </button>
              ))}
            </div>
          ) : (
            <EmptyState
              icon={Fingerprint}
              title="暂无 Flag 证据"
              description="工具输出与 Flag 线索将保存在这里。"
            />
          )}
        </section>

        <section className="thin-scrollbar min-h-0 overflow-auto p-3">
          {selected ? (
            <div className="flex flex-col gap-3">
              <div className="rounded-lg border border-border bg-card p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-mono text-sm">{selected.id}</div>
                    <div className="mt-1 text-xs text-muted-foreground">{selected.locator}</div>
                  </div>
                  <StatusPill tone={selected.confidence === "observed" ? "success" : selected.confidence === "inferred" ? "warning" : "neutral"}>
                    {confidenceLabel(selected.confidence)}
                  </StatusPill>
                </div>
                <div className="mt-3 grid grid-cols-1 gap-2 text-xs md:grid-cols-3">
                  <Detail label="附件" value={selected.artifact_id} mono />
                  <Detail label="片段" value={selected.chunk_id ?? "未绑定"} mono />
                  <Detail label="创建时间" value={formatTime(selected.created_at)} />
                </div>
                <p className="mt-3 whitespace-pre-wrap text-xs leading-relaxed text-muted-foreground">
                  {selected.note || "无备注"}
                </p>
              </div>
              <ArtifactViewer caseId={caseId} artifactId={selected.artifact_id} />
            </div>
          ) : (
            <EmptyState
              icon={Fingerprint}
              title="未选择证据"
              description="选择证据查看附件信息与内容预览。"
            />
          )}
        </section>
      </div>
    </div>
  );
}

function confidenceLabel(value: string): string { return value === "observed" ? "直接证据" : value === "inferred" ? "推断证据" : "待验证线索"; }

function Detail({
  label,
  value,
  mono = false,
}: {
  label: string;
  value: string;
  mono?: boolean;
}): JSX.Element {
  return (
    <div className="min-w-0 rounded-md border border-border bg-background/45 p-2">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={cn("mt-0.5 truncate text-xs", mono && "font-mono")}>{value}</div>
    </div>
  );
}
