import * as React from "react";
import { cn } from "../lib/cn";
import { Icon } from "./icon";

export interface CheckboxProps {
  checked: boolean;
  indeterminate?: boolean;
  onCheckedChange: (checked: boolean) => void;
  label?: React.ReactNode;
  ariaLabel?: string;
  title?: string;
  disabled?: boolean;
  className?: string;
  iconClassName?: string;
}

/**
 * Mirror of Vue ui/Checkbox.vue: visually-hidden native input + 22px rounded
 * box, accent fill when checked or indeterminate, ring on hover/focus-visible.
 */
export function Checkbox({
  checked,
  indeterminate = false,
  onCheckedChange,
  label,
  ariaLabel,
  title,
  disabled = false,
  className,
  iconClassName,
}: CheckboxProps) {
  const inputRef = React.useRef<HTMLInputElement | null>(null);
  const isIndeterminate = Boolean(indeterminate && !checked);

  React.useEffect(() => {
    if (inputRef.current) {
      inputRef.current.indeterminate = isIndeterminate;
    }
  }, [isIndeterminate]);

  const state = checked ? "checked" : isIndeterminate ? "indeterminate" : "unchecked";
  const isFilled = checked || isIndeterminate;

  return (
    <label
      data-slot="checkbox"
      title={title}
      className={cn(
        "group relative inline-flex items-center gap-2 select-none",
        disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer",
        className
      )}
    >
      <input
        ref={inputRef}
        type="checkbox"
        className="peer sr-only"
        checked={checked}
        disabled={disabled}
        aria-label={ariaLabel}
        onChange={(event) => onCheckedChange(event.target.checked)}
      />
      <span
        data-slot="checkbox-box"
        data-state={state}
        className={cn(
          "inline-flex size-[22px] shrink-0 items-center justify-center rounded-[7px]",
          "border border-(--border-color)",
          "bg-(--bg-secondary)/92",
          "transition-[border-color,background-color,box-shadow,transform] duration-(--dur-press) ease-out-strong",
          !disabled &&
            cn(
              "group-hover:border-(--accent-color)",
              "group-hover:shadow-[0_0_0_3px_var(--accent-14)]",
              "group-active:scale-95"
            ),
          "peer-focus-visible:border-(--accent-color)",
          "peer-focus-visible:shadow-[0_0_0_3px_var(--accent-14),0_0_0_1px_var(--accent-30)]",
          isFilled && "border-(--accent-color) bg-(--accent-color)"
        )}
      >
        {checked ? (
          <Icon name="check" size={13} strokeWidth={3} className={cn("text-white dark:text-black", iconClassName)} />
        ) : isIndeterminate ? (
          <Icon name="minus" size={13} strokeWidth={3} className={cn("text-white dark:text-black", iconClassName)} />
        ) : null}
      </span>
      {label != null && label !== "" && (
        <span className="text-sm font-medium text-[var(--text-primary)]">{label}</span>
      )}
    </label>
  );
}
