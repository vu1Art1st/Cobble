import { Circle } from "lucide-react";
import { memo, type ReactNode } from "react";

import { cn } from "@/lib/utils";

type StatusTone = "neutral" | "primary" | "success" | "warning" | "danger";

const toneClasses: Record<StatusTone, string> = {
  neutral: "border-border text-muted-foreground",
  primary: "border-primary/50 text-primary",
  success: "border-success/50 text-success",
  warning: "border-warning/50 text-warning",
  danger: "border-destructive/50 text-destructive",
};

interface StatusPillProps {
  children: ReactNode;
  tone?: StatusTone;
  className?: string;
  pulse?: boolean;
}

export const StatusPill = memo(function StatusPill({
  children,
  tone = "neutral",
  className,
  pulse = false,
}: StatusPillProps): JSX.Element {
  return (
    <span
      className={cn(
        "inline-flex min-h-5 items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] leading-none",
        toneClasses[tone],
        className,
      )}
    >
      <Circle className={cn("h-2 w-2 fill-current", pulse && "animate-pulse")} />
      <span className="truncate">{children}</span>
    </span>
  );
});
