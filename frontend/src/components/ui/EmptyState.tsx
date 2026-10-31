import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
interface EmptyStateProps { icon: LucideIcon; title: string; description?: string; action?: ReactNode; }
export function EmptyState({ icon: Icon, title, description, action }: EmptyStateProps): JSX.Element {
  return <div className="flex min-h-44 flex-col items-center justify-center gap-3 px-6 py-8 text-center"><span className="grid h-12 w-12 place-items-center rounded-lg bg-secondary text-muted-foreground"><Icon className="h-6 w-6" /></span><div className="text-base font-semibold">{title}</div>{description ? <p className="max-w-md text-xs leading-relaxed text-muted-foreground">{description}</p> : null}{action ? <div className="pt-1">{action}</div> : null}</div>;
}