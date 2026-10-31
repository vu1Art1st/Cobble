import { useQuery } from "@tanstack/react-query";

import { StatusPill } from "@/components/ui/StatusPill";
import { getArtifactContent } from "@/lib/api";
import { artifactPreview, shortenHash } from "@/lib/format";

interface ArtifactViewerProps {
  caseId: string;
  artifactId: string;
}

export function ArtifactViewer({ caseId, artifactId }: ArtifactViewerProps): JSX.Element {
  const artifact = useQuery({
    queryKey: ["artifact", caseId, artifactId],
    queryFn: () => getArtifactContent(caseId, artifactId),
  });

  if (artifact.isLoading) {
    return <p className="text-xs text-muted-foreground">读取 Artifact...</p>;
  }
  if (artifact.isError) {
    return <p className="text-xs text-destructive">{artifact.error.message}</p>;
  }
  if (!artifact.data) {
    return <p className="text-xs text-muted-foreground">未返回 Artifact 内容。</p>;
  }

  const contentType = artifact.data.content_type ?? "application/octet-stream";
  const textual =
    contentType.startsWith("text/") ||
    contentType.includes("json") ||
    contentType.includes("xml");

  return (
    <div className="flex min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <StatusPill tone="primary">{contentType}</StatusPill>
        <span className="font-mono">{artifact.data.bytes.byteLength} bytes</span>
        <span className="font-mono">sha256 {shortenHash(artifact.data.sha256)}</span>
      </div>
      <pre className="thin-scrollbar max-h-[420px] overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-background/60 p-2 font-mono text-xs leading-snug">
        {textual
          ? new TextDecoder().decode(artifact.data.bytes)
          : artifactPreview(artifact.data.bytes)}
      </pre>
    </div>
  );
}
