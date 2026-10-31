import type { ButtonHTMLAttributes } from "react";
import type { LucideIcon } from "lucide-react";

import { cn } from "@/lib/utils";

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  icon: LucideIcon;
  label: string;
  size?: "default" | "sm";
}

export function IconButton({
  icon: Icon,
  label,
  size = "default",
  className,
  ...props
}: IconButtonProps): JSX.Element {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cn(
        "flex items-center justify-center rounded-md text-muted-foreground transition-colors",
        "hover:bg-accent hover:text-foreground focus-visible:outline-none",
        "focus-visible:ring-1 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-45",
        size === "default" ? "h-7 w-7" : "h-6 w-6",
        className,
      )}
      {...props}
    >
      <Icon className={size === "default" ? "h-3.5 w-3.5" : "h-3 w-3"} />
    </button>
  );
}
