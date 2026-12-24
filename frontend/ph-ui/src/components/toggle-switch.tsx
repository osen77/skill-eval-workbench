import { cn } from "../lib/cn";

export interface ToggleSwitchProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  label?: string;
  ariaLabel?: string;
  disabled?: boolean;
  labelPosition?: "left" | "right";
  size?: "sm" | "md";
  className?: string;
}

/**
 * Mirror of Vue ui/ToggleSwitch.vue: 44x24 track (28x16 sm), accent when
 * checked, focus ring on the track.
 */
export function ToggleSwitch({
  checked,
  onCheckedChange,
  label,
  ariaLabel,
  disabled = false,
  labelPosition = "right",
  size = "md",
  className,
}: ToggleSwitchProps) {
  const sm = size === "sm";
  return (
    <label
      className={cn(
        "relative inline-flex items-center gap-2",
        disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer",
        className
      )}
    >
      <input
        type="checkbox"
        role="switch"
        data-slot="switch"
        className="peer absolute size-0 opacity-0"
        checked={checked}
        disabled={disabled}
        aria-label={ariaLabel}
        onChange={(event) => onCheckedChange(event.target.checked)}
      />
      <span
        data-slot="switch-track"
        data-state={checked ? "checked" : "unchecked"}
        className={cn(
          "relative shrink-0 rounded-full",
          sm ? "h-4 w-7" : "h-6 w-11",
          checked ? "bg-(--accent-color)" : "bg-(--border-primary)",
          "transition-[background-color] duration-(--dur-press) ease-out-strong",
          "peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-(--focus-ring)",
          labelPosition === "left" && "order-1"
        )}
      >
        <span
          data-slot="switch-thumb"
          className={cn(
            "absolute rounded-full bg-white shadow-sm",
            "transition-transform duration-(--dur-press) ease-out-strong",
            "top-0.5 left-0.5",
            sm ? "size-3" : "size-5",
            checked && (sm ? "translate-x-3" : "translate-x-5")
          )}
        />
      </span>
      {label && (
        <span
          className={cn(
            "text-sm font-medium text-(--text-primary)",
            labelPosition === "left" && "order-0"
          )}
        >
          {label}
        </span>
      )}
    </label>
  );
}
