import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

interface EmptyStateProps {
  icon: LucideIcon;
  title: string;
  description: string;
  action?: ReactNode;
}

export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
}: EmptyStateProps): JSX.Element {
  return (
    <div className="flex min-h-44 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
      <Icon className="h-8 w-8 text-muted-foreground" />
      <div className="text-sm font-semibold">{title}</div>
      <p className="max-w-lg text-xs leading-relaxed text-muted-foreground">{description}</p>
      {action ? <div className="pt-1">{action}</div> : null}
    </div>
  );
}
