import * as Switch from "@radix-ui/react-switch";
import { cn } from "@/lib/utils";
interface ToggleProps { checked: boolean; label: string; disabled?: boolean; onChange: (checked: boolean) => void; }
export function Toggle({ checked, label, disabled = false, onChange }: ToggleProps): JSX.Element {
  return <Switch.Root checked={checked} aria-label={label} title={label} disabled={disabled} onCheckedChange={onChange} className={cn("relative h-5 w-9 shrink-0 rounded-full border transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:opacity-45", checked ? "border-primary bg-primary" : "border-input bg-secondary")}><Switch.Thumb className="block h-3.5 w-3.5 translate-x-0.5 rounded-full bg-card transition-transform data-[state=checked]:translate-x-[18px]" /></Switch.Root>;
}