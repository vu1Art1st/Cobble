import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

interface PanelProps {
  title?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
}

export function Panel({ title, actions, children, className }: PanelProps): JSX.Element {
  return (
    <section className={cn("flex min-h-0 flex-col border-border", className)}>
      {title || actions ? (
        <header className="flex min-h-9 shrink-0 items-center gap-2 border-b border-border px-3 py-1.5">
          <div className="min-w-0 flex-1 truncate text-sm font-semibold">{title}</div>
          {actions ? <div className="flex shrink-0 items-center gap-1">{actions}</div> : null}
        </header>
      ) : null}
      {children}
    </section>
  );
}
