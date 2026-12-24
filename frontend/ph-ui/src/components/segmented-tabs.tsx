import type { ReactNode } from "react";
import { cn } from "../lib/cn";

export interface SegmentedTabOption {
  key: string;
  label: string;
  /** Shown but not selectable (e.g. unsupported by the current model). */
  disabled?: boolean;
  /** Hover hint, e.g. the full spec of a short label or why it is disabled. */
  title?: string;
  /** Leading icon supplied by the host. */
  icon?: ReactNode;
  /** Render only the icon; `label` stays the accessible name. */
  iconOnly?: boolean;
}

export interface SegmentedTabsProps {
  options: SegmentedTabOption[];
  value: string;
  onValueChange: (key: string) => void;
  /**
   * "pill": gray container + white selected pill + shadow (board view /
   * plan filter segments share this one look — do not fork it per host).
   */
  variant?: "default" | "pill";
  /** pill variant font size: md=14px (board view), sm=12px (plan filter). */
  size?: "sm" | "md";
  className?: string;
}

/** Mirror of Vue ui/SegmentedTabs.vue. */
export function SegmentedTabs({
  options,
  value,
  onValueChange,
  variant = "default",
  size = "sm",
  className,
}: SegmentedTabsProps) {
  const pill = variant === "pill";
  return (
    <div
      role="tablist"
      className={cn(
        "flex gap-1 rounded-lg",
        // overflow-x stays on the host, never here: an implicit scroll box
        // clips the selected pill's box-shadow (see Vue comment).
        pill && "inline-flex max-w-full rounded-full bg-(--bg-tertiary) p-[3px]",
        className
      )}
    >
      {options.map((option) => {
        const active = value === option.key;
        return (
          <button
            key={option.key}
            type="button"
            role="tab"
            aria-selected={active}
            aria-label={option.iconOnly ? option.label : undefined}
            title={option.title}
            disabled={option.disabled}
            onClick={() => onValueChange(option.key)}
            className={cn(
              "rounded-full border-0 bg-transparent font-medium cursor-pointer",
              "text-(--text-secondary)",
              "transition-[background-color,color] duration-(--dur-hover) ease-out-strong",
              !active && "hover:bg-[color-mix(in_srgb,var(--text-primary)_6%,transparent)]",
              "outline-none focus-visible:outline-2 focus-visible:outline-(--focus-ring)",
              !pill && "px-2 py-1 text-xs",
              !pill && active && "bg-(--bg-tertiary) text-(--text-primary)",
              pill && "whitespace-nowrap",
              pill && (size === "md" ? "px-4 py-1 text-sm" : "px-3 py-1 text-xs"),
              pill && active && "bg-(--bg-primary) text-(--text-primary) shadow-md",
              option.icon != null && "inline-flex items-center justify-center gap-1",
              // Icon-only tabs stay square instead of a wide text pill.
              option.iconOnly && "px-1.5",
              "disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent"
            )}
          >
            {option.icon}
            {!option.iconOnly && option.label}
          </button>
        );
      })}
    </div>
  );
}
