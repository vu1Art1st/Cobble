import { cn } from "@/lib/utils";

interface ProgressBarProps {
  value: number;
  label?: string;
  tone?: "primary" | "warning" | "danger";
}

export function ProgressBar({
  value,
  label,
  tone = "primary",
}: ProgressBarProps): JSX.Element {
  const bounded = Math.max(0, Math.min(100, value));
  return (
    <div className="flex items-center gap-2">
      {label ? <span className="w-20 shrink-0 text-[11px] text-muted-foreground">{label}</span> : null}
      <div className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-secondary">
        <div
          className={cn(
            "h-full rounded-full transition-[width]",
            tone === "primary" && "bg-primary",
            tone === "warning" && "bg-warning",
            tone === "danger" && "bg-destructive",
          )}
          style={{ width: `${bounded}%` }}
        />
      </div>
      <span className="w-10 shrink-0 text-right text-[11px] text-muted-foreground">
        {Math.round(bounded)}%
      </span>
    </div>
  );
}
