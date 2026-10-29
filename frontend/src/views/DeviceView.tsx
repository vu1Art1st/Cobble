import {
  Cable,
  Check,
  Code2,
  FileUp,
  Loader2,
  Play,
  RefreshCcw,
  SearchCode,
  ShieldAlert,
  Smartphone,
  StopCircle,
  X,
} from "lucide-react";
import { useEffect, useRef, useState, type ChangeEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import {
  cancelHarness,
  decideApproval,
  getHarnessStatus,
  ingestApk,
  invokeTool,
  listApprovals,
  listArtifacts,
  listToolRuns,
  restartHarness,
  startHarness,
} from "@/lib/api";
import {
  errorSummary,
  formatDuration,
  formatTime,
  humanStatus,
  resultSummary,
  shortenHash,
} from "@/lib/format";
import { useWorkspaceStore } from "@/stores/workspace";
import type {
  Approval,
  Artifact,
  JsonObject,
  ToolCallInvokeRequest,
  ToolCallResult,
  ToolName,
  ToolRun,
} from "@/types/domain";

const TOOL_NAMES: readonly ToolName[] = [
  "case",
  "device",
  "frida",
  "reverse",
  "network",
  "evidence",
];

export function DeviceView(): JSX.Element {
  const queryClient = useQueryClient();
  const caseId = useWorkspaceStore((state) => state.selectedCaseId);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const selectToolRun = useWorkspaceStore((state) => state.selectToolRun);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [selectedArtifactId, setSelectedArtifactId] = useState<string | null>(null);
  const [className, setClassName] = useState("");
  const [lastDeviceInfo, setLastDeviceInfo] = useState<ToolCallResult | null>(null);
  const [lastInstall, setLastInstall] = useState<ToolCallResult | null>(null);
  const [lastJadx, setLastJadx] = useState<ToolCallResult | null>(null);

  const harness = useQuery({ queryKey: ["harness"], queryFn: getHarnessStatus });
  const artifacts = useQuery({
    queryKey: ["artifacts", caseId],
    queryFn: () => listArtifacts(caseId ?? ""),
    enabled: caseId !== null,
  });
  const approvals = useQuery({
    queryKey: ["approvals", caseId],
    queryFn: () => listApprovals(caseId ?? ""),
    enabled: caseId !== null,
  });
  const toolRuns = useQuery({
    queryKey: ["tool-runs", caseId],
    queryFn: () => listToolRuns(caseId ?? ""),
    enabled: caseId !== null,
  });

  const apkArtifacts = (artifacts.data?.artifacts ?? []).filter(
    (artifact) => artifact.source_kind === "sample.apk",
  );
  const selectedArtifact =
    apkArtifacts.find((artifact) => artifact.id === selectedArtifactId) ??
    apkArtifacts[0] ??
    null;
  const runsByCase = toolRuns.data?.tool_runs ?? [];
  const installApprovals = (approvals.data?.approvals ?? []).filter(
    (approval) =>
      approval.tool === "device" &&
      approval.action === "install" &&
      (approval.status === "pending" ||
        (approval.status === "approved" && approval.consumed_at === null)),
  );

  useEffect(() => {
    if (selectedArtifactId === null && apkArtifacts[0] !== undefined) {
      setSelectedArtifactId(apkArtifacts[0].id);
    }
  }, [apkArtifacts, selectedArtifactId]);

  const upload = useMutation({
    mutationFn: (file: File) => ingestApk(caseId ?? "", file),
    onSuccess: (artifact) => {
      setSelectedArtifactId(artifact.id);
      void queryClient.invalidateQueries({ queryKey: ["artifacts", caseId] });
    },
  });
  const deviceInfo = useMutation({
    mutationFn: () =>
      invokeTool({
        case_id: caseId ?? "",
        tool: "device",
        action: "info",
        arguments: {},
        idempotency_key: `ui-device-info-${Date.now()}`,
      }),
    onSuccess: (result) => {
      setLastDeviceInfo(result);
      void refreshToolData(queryClient, caseId);
    },
  });
  const install = useMutation({
    mutationFn: (artifact: Artifact) =>
      invokeTool({
        case_id: caseId ?? "",
        tool: "device",
        action: "install",
        arguments: { artifact_id: artifact.id },
        idempotency_key: `ui-device-install-${artifact.id}-${Date.now()}`,
      }),
    onSuccess: (result) => {
      setLastInstall(result);
      void refreshToolData(queryClient, caseId);
    },
  });
  const approveInstall = useMutation({
    mutationFn: async (approval: Approval) => {
      const run = runsByCase.find((item) => item.id === approval.run_id);
      if (run === undefined) {
        throw new Error("审批关联的 Tool Run 尚未载入");
      }
      const request = requestFromRun(run);
      if (request === null) {
        throw new Error("审批请求不符合本地工具调用契约");
      }
      const decided = await decideApproval(approval.id, {
        decision: "approved",
        actor: "local-operator",
        reason: "已在 Device 页面核对授权 APK、目标设备和单次安装影响",
      });
      if (decided.status === "approved") {
        return invokeTool(request);
      }
      throw new Error("审批未进入批准状态");
    },
    onSuccess: (result) => {
      setLastInstall(result);
      void refreshToolData(queryClient, caseId);
    },
  });
  const rejectInstall = useMutation({
    mutationFn: (approval: Approval) =>
      decideApproval(approval.id, {
        decision: "rejected",
        actor: "local-operator",
        reason: "在 Device 页面拒绝了本次安装",
      }),
    onSuccess: () => void refreshToolData(queryClient, caseId),
  });
  const jadx = useMutation({
    mutationFn: () => {
      if (selectedArtifact === null) {
        throw new Error("请先导入并选择 APK");
      }
      return invokeTool({
        case_id: caseId ?? "",
        tool: "reverse",
        action: "jadx_class",
        arguments: {
          artifact_id: selectedArtifact.id,
          class_name: className.trim(),
        },
        idempotency_key: `ui-jadx-${selectedArtifact.id}-${Date.now()}`,
      });
    },
    onSuccess: (result) => {
      setLastJadx(result);
      void refreshToolData(queryClient, caseId);
    },
  });
  const start = useMutation({
    mutationFn: startHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const restart = useMutation({
    mutationFn: restartHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const cancel = useMutation({
    mutationFn: cancelHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });

  const onFileChange = (event: ChangeEvent<HTMLInputElement>): void => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (file !== undefined && caseId !== null) {
      upload.mutate(file);
    }
  };

  if (caseId === null) {
    return (
      <div className="flex min-h-0 flex-1 bg-background">
        <EmptyState
          icon={Smartphone}
          title="未选择案件"
          description="APK、安装请求和 JADX 输出都按 case 隔离。请先在案件页选择或创建授权案件。"
        />
      </div>
    );
  }

  const latestInstallRun = runsByCase.find(
    (run) => run.tool === "device" && run.action === "install",
  );
  const latestJadxRun = runsByCase.find(
    (run) => run.tool === "reverse" && run.action === "jadx_class",
  );
  const pendingForSelected =
    selectedArtifact === null
      ? undefined
      : installApprovals.find(
          (approval) =>
            runArtifactId(runsByCase.find((run) => run.id === approval.run_id)) ===
            selectedArtifact.id,
        );
  const jadxPreview = lastJadx?.preview ?? runPreview(latestJadxRun);
  const jadxEvidenceId =
    resultEvidenceId(lastJadx) ?? runEvidenceId(latestJadxRun);
  const openEvidence = (evidenceId: string): void => {
    selectEvidence(evidenceId);
    setActiveView("evidence");
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex min-h-11 shrink-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
        <Smartphone className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">Device Lane</span>
        <StatusPill tone="primary">{caseId}</StatusPill>
        <StatusPill tone={harness.data?.running ? "success" : "neutral"}>
          runtime {harness.data?.running ? "运行中" : "未运行"}
        </StatusPill>
        <span className="ml-auto text-[11px] text-muted-foreground">
          ADB 安装与 JADX 查询统一经过 ToolBroker
        </span>
      </div>

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-px overflow-auto bg-border xl:grid-cols-[minmax(0,1.25fr)_minmax(340px,0.75fr)]">
        <section className="flex min-w-0 flex-col gap-px bg-border">
          <div className="bg-card p-3">
            <div className="flex flex-wrap items-center gap-2">
              <FileUp className="h-4 w-4 text-primary" />
              <span className="text-sm font-semibold">APK Ingest</span>
              {upload.isPending ? (
                <StatusPill tone="primary" pulse>
                  上传中
                </StatusPill>
              ) : null}
              <Button
                className="ml-auto"
                size="sm"
                disabled={upload.isPending}
                onClick={() => fileInputRef.current?.click()}
              >
                <FileUp className="h-3.5 w-3.5" />
                导入 APK
              </Button>
              <input
                ref={fileInputRef}
                className="hidden"
                type="file"
                accept=".apk,application/vnd.android.package-archive"
                onChange={onFileChange}
              />
            </div>
            <p className="mt-2 text-xs text-muted-foreground">
              文件只写入 case 内容寻址 Artifact；路径不会进入工具参数，原始 SHA256
              用于安装与查询校验。
            </p>
            {upload.error ? <ErrorLine message={upload.error.message} /> : null}
            {artifactError(artifacts.error)}
            <div className="mt-3 divide-y divide-border border-y border-border">
              {artifacts.isLoading ? (
                <div className="flex items-center gap-2 py-3 text-xs text-muted-foreground">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  读取 APK Artifact
                </div>
              ) : apkArtifacts.length === 0 ? (
                <div className="py-5 text-center text-xs text-muted-foreground">
                  尚无 APK。导入后会自动选中该 Artifact。
                </div>
              ) : (
                apkArtifacts.map((artifact) => (
                  <button
                    key={artifact.id}
                    type="button"
                    className={`grid w-full grid-cols-[minmax(0,1fr)_auto] gap-2 px-1 py-2 text-left transition-colors hover:bg-accent/60 ${
                      selectedArtifact?.id === artifact.id ? "bg-primary/5" : ""
                    }`}
                    onClick={() => setSelectedArtifactId(artifact.id)}
                  >
                    <span className="min-w-0">
                      <span className="block truncate font-mono text-xs">{artifact.id}</span>
                      <span className="mt-0.5 block truncate text-[11px] text-muted-foreground">
                        SHA256 {shortenHash(artifact.sha256, 16)}
                      </span>
                    </span>
                    <span className="self-center text-right text-[11px] text-muted-foreground">
                      {formatBytes(artifact.size_bytes)}
                    </span>
                  </button>
                ))
              )}
            </div>
          </div>

          <div className="bg-card p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Cable className="h-4 w-4 text-primary" />
              <span className="text-sm font-semibold">审批与安装</span>
              <Button
                className="ml-auto"
                size="sm"
                variant="outline"
                disabled={deviceInfo.isPending}
                onClick={() => deviceInfo.mutate()}
              >
                {deviceInfo.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <RefreshCcw className="h-3.5 w-3.5" />
                )}
                读取设备
              </Button>
              <Button
                size="sm"
                disabled={
                  selectedArtifact === null ||
                  install.isPending ||
                  pendingForSelected !== undefined
                }
                onClick={() => selectedArtifact && install.mutate(selectedArtifact)}
              >
                {install.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <ShieldAlert className="h-3.5 w-3.5" />
                )}
                请求安装
              </Button>
            </div>
            {selectedArtifact === null ? (
              <p className="mt-2 text-xs text-muted-foreground">选择 APK 后才能请求安装。</p>
            ) : null}
            {install.error ? <ErrorLine message={install.error.message} /> : null}
            {deviceInfo.error ? <ErrorLine message={deviceInfo.error.message} /> : null}
            {lastDeviceInfo ? (
              <ResultBlock
                title="设备响应"
                result={lastDeviceInfo}
                onOpenRun={() => selectToolRun(lastDeviceInfo.run_id)}
              />
            ) : null}
            {lastInstall ? (
              <ResultBlock
                title={lastInstall.status === "awaiting_approval" ? "安装待审批" : "安装结果"}
                result={lastInstall}
                onOpenRun={() => selectToolRun(lastInstall.run_id)}
              />
            ) : latestInstallRun ? (
              <RunLine run={latestInstallRun} />
            ) : null}

            <div className="mt-3 space-y-2">
              {installApprovals.length === 0 ? (
                <p className="rounded border border-dashed border-border px-3 py-3 text-xs text-muted-foreground">
                  当前没有待审批安装。请求安装后会在此显示单次审批。
                </p>
              ) : (
                installApprovals.map((approval) => {
                  const run = runsByCase.find((item) => item.id === approval.run_id);
                  const isPendingDecision = approval.status === "pending";
                  return (
                    <div
                      key={approval.id}
                      className="rounded-md border border-warning/50 bg-warning/5 p-2"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <ShieldAlert className="h-3.5 w-3.5 text-warning" />
                        <span className="text-xs font-medium">
                          {isPendingDecision ? "等待审批" : "已批准，待执行"}
                        </span>
                        <StatusPill tone="warning">{approval.risk}</StatusPill>
                        <span className="ml-auto text-[11px] text-muted-foreground">
                          {formatTime(approval.created_at)}
                        </span>
                      </div>
                      <pre className="mt-2 max-h-24 overflow-auto whitespace-pre-wrap break-all rounded bg-background/60 p-2 font-mono text-[10px] text-muted-foreground">
                        {approval.arguments_summary}
                      </pre>
                      <div className="mt-2 flex flex-wrap items-center gap-2">
                        <Button
                          size="sm"
                          disabled={
                            run === undefined ||
                            approveInstall.isPending ||
                            rejectInstall.isPending
                          }
                          onClick={() => approveInstall.mutate(approval)}
                        >
                          <Check className="h-3.5 w-3.5" />
                          {isPendingDecision ? "批准并安装" : "继续执行"}
                        </Button>
                        {isPendingDecision ? (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={approveInstall.isPending || rejectInstall.isPending}
                            onClick={() => rejectInstall.mutate(approval)}
                          >
                            <X className="h-3.5 w-3.5" />
                            拒绝
                          </Button>
                        ) : null}
                        {run ? (
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => selectToolRun(run.id)}
                          >
                            Tool Run
                          </Button>
                        ) : null}
                      </div>
                      {approveInstall.error ? (
                        <ErrorLine message={approveInstall.error.message} />
                      ) : null}
                      {rejectInstall.error ? (
                        <ErrorLine message={rejectInstall.error.message} />
                      ) : null}
                    </div>
                  );
                })
              )}
            </div>
          </div>

          <div className="bg-card p-3">
            <div className="flex flex-wrap items-center gap-2">
              <SearchCode className="h-4 w-4 text-primary" />
              <span className="text-sm font-semibold">JADX 类查询</span>
              <span className="text-[11px] text-muted-foreground">
                {selectedArtifact?.id ?? "未选择 APK"}
              </span>
            </div>
            <form
              className="mt-3 flex flex-col gap-2 sm:flex-row"
              onSubmit={(event) => {
                event.preventDefault();
                if (className.trim().length > 0) {
                  jadx.mutate();
                }
              }}
            >
              <input
                className="h-8 min-w-0 flex-1 rounded-md border border-input bg-background px-2 font-mono text-xs outline-none focus:border-ring"
                value={className}
                placeholder="com.example.Target"
                aria-label="JADX 类名"
                onChange={(event) => setClassName(event.target.value)}
              />
              <Button
                type="submit"
                size="sm"
                disabled={
                  selectedArtifact === null ||
                  className.trim().length === 0 ||
                  jadx.isPending
                }
              >
                {jadx.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Code2 className="h-3.5 w-3.5" />
                )}
                查询类
              </Button>
            </form>
            {jadx.error ? <ErrorLine message={jadx.error.message} /> : null}
            {lastJadx ? (
              <ResultBlock
                title="反编译结果"
                result={lastJadx}
                onOpenRun={() => selectToolRun(lastJadx.run_id)}
                onOpenEvidence={
                  resultEvidenceId(lastJadx)
                    ? () => openEvidence(resultEvidenceId(lastJadx) ?? "")
                    : undefined
                }
              />
            ) : latestJadxRun ? (
              <RunLine
                run={latestJadxRun}
                onOpenEvidence={
                  jadxEvidenceId
                    ? () => openEvidence(jadxEvidenceId)
                    : undefined
                }
              />
            ) : null}
            {jadxPreview.length > 0 ? (
              <pre className="thin-scrollbar mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-background p-2 font-mono text-[10px] leading-relaxed">
                {jadxPreview.join("\n")}
              </pre>
            ) : null}
          </div>
        </section>

        <aside className="flex min-w-0 flex-col gap-px bg-border">
          <div className="bg-card p-3">
            <div className="flex items-center gap-2">
              <Play className="h-4 w-4 text-primary" />
              <span className="text-sm font-semibold">DSH Runtime</span>
              <StatusPill
                className="ml-auto"
                tone={harness.data?.running ? "success" : "warning"}
              >
                {harness.data?.profile ?? "读取中"}
              </StatusPill>
            </div>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button
                size="sm"
                disabled={start.isPending || harness.data?.running}
                onClick={() => start.mutate()}
              >
                <Play className="h-3.5 w-3.5" />
                启动
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={restart.isPending || !harness.data?.running}
                onClick={() => restart.mutate()}
              >
                <RefreshCcw className="h-3.5 w-3.5" />
                重启
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={cancel.isPending || !harness.data?.running}
                onClick={() => cancel.mutate()}
              >
                <StopCircle className="h-3.5 w-3.5" />
                取消
              </Button>
            </div>
            {start.error || restart.error || cancel.error ? (
              <ErrorLine
                message={
                  start.error?.message ??
                  restart.error?.message ??
                  cancel.error?.message ??
                  ""
                }
              />
            ) : null}
          </div>

          <div className="bg-card p-3">
            <div className="text-xs font-semibold">运行边界</div>
            <dl className="mt-3 grid grid-cols-[88px_minmax(0,1fr)] gap-x-2 gap-y-2 text-[11px]">
              <dt className="text-muted-foreground">单写者</dt>
              <dd>ADB 安装持有 DeviceLane lease</dd>
              <dt className="text-muted-foreground">审批</dt>
              <dd>R2 请求只绑定当前 run，批准后消费一次</dd>
              <dt className="text-muted-foreground">安装输入</dt>
              <dd className="break-all font-mono">
                {selectedArtifact?.id ?? "未选择"}
              </dd>
              <dt className="text-muted-foreground">JADX 版本</dt>
              <dd>1.5.6 / Java 17</dd>
            </dl>
          </div>

          <div className="bg-card p-3">
            <div className="text-xs font-semibold">最近 Device Records</div>
            <div className="mt-2 space-y-2">
              {runsByCase
                .filter(
                  (run) =>
                    (run.tool === "device" &&
                      ["info", "install"].includes(run.action)) ||
                    (run.tool === "reverse" && run.action === "jadx_class"),
                )
                .slice(0, 6)
                .map((run) => (
                  <button
                    key={run.id}
                    type="button"
                    className="grid w-full grid-cols-[minmax(0,1fr)_auto] gap-2 rounded border border-border px-2 py-1.5 text-left hover:bg-accent/60"
                    onClick={() => selectToolRun(run.id)}
                  >
                    <span className="min-w-0">
                      <span className="block truncate text-xs">
                        {run.tool}.{run.action}
                      </span>
                      <span className="block truncate text-[10px] text-muted-foreground">
                        {resultSummary(run.result)}
                      </span>
                    </span>
                    <span className="self-center text-[10px] text-muted-foreground">
                      {humanStatus(run.status)}
                    </span>
                  </button>
                ))}
              {runsByCase.length === 0 ? (
                <p className="text-xs text-muted-foreground">尚无工具记录。</p>
              ) : null}
            </div>
          </div>
        </aside>
      </div>
    </div>
  );
}

function ErrorLine({ message }: { message: string }): JSX.Element {
  return (
    <p className="mt-2 break-words text-[11px] text-destructive" role="alert">
      {message}
    </p>
  );
}

function ResultBlock({
  title,
  result,
  onOpenRun,
  onOpenEvidence,
}: {
  title: string;
  result: ToolCallResult;
  onOpenRun: () => void;
  onOpenEvidence?: () => void;
}): JSX.Element {
  return (
    <div className="mt-3 rounded-md border border-border bg-secondary/30 p-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs font-medium">{title}</span>
        <StatusPill
          tone={
            result.status === "completed"
              ? "success"
              : result.status === "awaiting_approval"
                ? "warning"
                : result.ok
                  ? "primary"
                  : "danger"
          }
        >
          {humanStatus(result.status)}
        </StatusPill>
        <span className="ml-auto text-[10px] text-muted-foreground">
          {formatDuration(result.usage.wall_ms)}
        </span>
      </div>
      <p className="mt-2 whitespace-pre-wrap break-words text-xs text-muted-foreground">
        {result.ok ? result.summary : errorSummary(result.error)}
      </p>
      {result.preview.length > 0 ? (
        <pre className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words rounded bg-background/60 p-2 font-mono text-[10px]">
          {result.preview.join("\n")}
        </pre>
      ) : null}
      <div className="mt-2 flex flex-wrap items-center gap-2 text-[10px] text-muted-foreground">
        <span className="font-mono">run {result.run_id}</span>
        {result.artifacts[0] ? (
          <span className="font-mono">
            artifact {shortenHash(result.artifacts[0].id, 16)}
          </span>
        ) : null}
        {onOpenEvidence ? (
          <Button
            className="h-6 px-2 text-[10px]"
            size="sm"
            variant="outline"
            onClick={onOpenEvidence}
          >
            打开证据
          </Button>
        ) : null}
        <Button
          className="ml-auto h-6 px-2 text-[10px]"
          size="sm"
          variant="ghost"
          onClick={onOpenRun}
        >
          查看记录
        </Button>
      </div>
    </div>
  );
}

function RunLine({
  run,
  onOpenEvidence,
}: {
  run: ToolRun;
  onOpenEvidence?: () => void;
}): JSX.Element {
  return (
    <div className="mt-2 flex flex-wrap items-center gap-2 rounded border border-border px-2 py-1.5 text-[11px] text-muted-foreground">
      <span className="font-mono">{run.id}</span>
      <span>{humanStatus(run.status)}</span>
      <span className="min-w-0 flex-1 truncate">
        {run.error ? errorSummary(run.error) : resultSummary(run.result)}
      </span>
      <span>{formatTime(run.created_at)}</span>
      {onOpenEvidence ? (
        <Button
          className="h-6 px-2 text-[10px]"
          size="sm"
          variant="ghost"
          onClick={onOpenEvidence}
        >
          证据
        </Button>
      ) : null}
    </div>
  );
}

function artifactError(error: Error | null): JSX.Element | null {
  return error ? <ErrorLine message={error.message} /> : null;
}

function requestFromRun(run: ToolRun): ToolCallInvokeRequest | null {
  const tool = run.request.tool;
  const action = run.request.action;
  const caseId = run.request.case_id;
  const argumentsValue = run.request.arguments;
  const idempotencyKey = run.request.idempotency_key;
  if (
    typeof tool !== "string" ||
    !TOOL_NAMES.includes(tool as ToolName) ||
    typeof action !== "string" ||
    typeof caseId !== "string" ||
    typeof idempotencyKey !== "string" ||
    typeof argumentsValue !== "object" ||
    argumentsValue === null ||
    Array.isArray(argumentsValue)
  ) {
    return null;
  }
  const taskId = run.request.task_id;
  return {
    case_id: caseId,
    task_id: typeof taskId === "string" ? taskId : null,
    tool: tool as ToolName,
    action,
    arguments: argumentsValue as JsonObject,
    idempotency_key: idempotencyKey,
  };
}

function runArtifactId(run: ToolRun | undefined): string | null {
  if (run === undefined) {
    return null;
  }
  const argumentsValue = run.request.arguments;
  if (
    typeof argumentsValue === "object" &&
    argumentsValue !== null &&
    !Array.isArray(argumentsValue) &&
    typeof argumentsValue.artifact_id === "string"
  ) {
    return argumentsValue.artifact_id;
  }
  return null;
}

function runPreview(run: ToolRun | undefined): string[] {
  const preview = run?.result?.preview;
  if (!Array.isArray(preview)) {
    return [];
  }
  return preview.filter((line): line is string => typeof line === "string");
}

function resultEvidenceId(result: ToolCallResult | null): string | null {
  const value = result?.facts.evidence_id;
  return typeof value === "string" ? value : null;
}

function runEvidenceId(run: ToolRun | undefined): string | null {
  const facts = run?.result?.facts;
  if (
    typeof facts === "object" &&
    facts !== null &&
    !Array.isArray(facts) &&
    typeof facts.evidence_id === "string"
  ) {
    return facts.evidence_id;
  }
  return null;
}

function formatBytes(value: number): string {
  if (value < 1024) {
    return `${value} B`;
  }
  if (value < 1024 * 1024) {
    return `${(value / 1024).toFixed(1)} KiB`;
  }
  return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
}

async function refreshToolData(
  queryClient: ReturnType<typeof useQueryClient>,
  caseId: string | null,
): Promise<void> {
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: ["approvals", caseId] }),
    queryClient.invalidateQueries({ queryKey: ["tool-runs", caseId] }),
    queryClient.invalidateQueries({ queryKey: ["evidence", caseId] }),
  ]);
}
