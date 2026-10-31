import { memo, type ReactNode } from "react";
import { cn } from "@/lib/utils";
type StatusTone = "neutral" | "primary" | "success" | "warning" | "danger";
const toneClasses: Record<StatusTone, string> = {
  neutral: "border-border bg-secondary text-secondary-foreground",
  primary: "border-primary/30 bg-accent text-accent-foreground",
  success: "border-success/30 bg-success/10 text-success",
  warning: "border-warning/30 bg-highlight/30 text-warning",
  danger: "border-destructive/30 bg-destructive/10 text-destructive",
};
export const StatusPill = memo(function StatusPill({ children, tone = "neutral", className, pulse = false }: { children: ReactNode; tone?: StatusTone; className?: string; pulse?: boolean }): JSX.Element {
  return <span className={cn("inline-flex min-h-6 items-center gap-1.5 rounded border px-2 py-0.5 text-xs leading-none", toneClasses[tone], className)}><span className={cn("h-1.5 w-1.5 shrink-0 rounded-full bg-current", pulse && "animate-pulse")} /><span className="truncate">{children}</span></span>;
});