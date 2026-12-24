import * as React from "react";
import { cn } from "../lib/cn";
import { inputControlClass } from "./input";
import { Icon } from "./icon";

export interface NumberStepperProps {
  value: number;
  onValueChange: (value: number) => void;
  min?: number;
  max?: number;
  /** Button step (default 1, like vue-number-input). */
  step?: number;
  id?: string;
  ariaLabel?: string;
  disabled?: boolean;
  className?: string;
}

/**
 * React equivalent of the Vue app's `vue-number-input` in its
 * `inline center controls` configuration (Global.vue's three numeric
 * fields): a centered number input flanked by −/+ buttons.
 *
 * - Buttons clamp to [min, max] and disable at the bounds.
 * - Typed values commit clamped immediately and the field displays the
 *   committed value (vue-number-input's aggressive clamp) — the input
 *   never holds an out-of-range value, so the surrounding form's
 *   native min/max validation can never block submission. Only an
 *   unparsable draft ("" mid-edit) is kept locally, and it snaps back
 *   to the committed value on blur.
 * - The buttons are type="button": the stepper lives inside the global
 *   settings form and must never submit it.
 */
export function NumberStepper({
  value,
  onValueChange,
  min,
  max,
  step = 1,
  id,
  ariaLabel,
  disabled = false,
  className,
}: NumberStepperProps) {
  // null → mirror the prop; a string → the user is mid-edit.
  const [draft, setDraft] = React.useState<string | null>(null);
  const display = draft ?? String(value);

  const clamp = (n: number): number => {
    let out = n;
    if (min !== undefined && out < min) out = min;
    if (max !== undefined && out > max) out = max;
    return out;
  };

  const handleChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const raw = event.target.value;
    const parsed = Number(raw);
    if (raw.trim() === "" || !Number.isFinite(parsed)) {
      setDraft(raw); // nothing to commit yet; keep what was typed
      return;
    }
    setDraft(null);
    onValueChange(clamp(parsed));
  };

  const stepBy = (delta: number) => {
    const base = Number.isFinite(value) ? value : (min ?? 0);
    setDraft(null);
    onValueChange(clamp(base + delta));
  };

  const minusDisabled = disabled || (min !== undefined && value <= min);
  const plusDisabled = disabled || (max !== undefined && value >= max);

  const buttonClass = cn(
    "flex h-10 w-10 shrink-0 cursor-pointer items-center justify-center",
    "rounded-lg border border-(--border-color) bg-(--bg-primary) text-(--text-secondary) outline-none focus-visible:border-(--focus-ring) focus-visible:ring-3 focus-visible:ring-(--focus-ring)/50",
    "transition-[background-color,color] duration-(--dur-hover) ease-out-strong",
    "hover:bg-(--hover-bg) hover:text-(--text-primary)",
    "disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-(--bg-primary)"
  );

  return (
    <div className={cn("flex items-center gap-1", className)}>
      <button
        type="button"
        className={buttonClass}
        disabled={minusDisabled}
        aria-label="-"
        onClick={() => stepBy(-step)}
      >
        <Icon name="remove" size={16} />
      </button>
      <input
        id={id}
        type="number"
        inputMode="numeric"
        className={cn(
          inputControlClass,
          "no-spin w-24 text-center [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
        )}
        value={display}
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        aria-label={ariaLabel}
        onChange={handleChange}
        onBlur={() => setDraft(null)}
      />
      <button
        type="button"
        className={buttonClass}
        disabled={plusDisabled}
        aria-label="+"
        onClick={() => stepBy(step)}
      >
        <Icon name="add" size={16} />
      </button>
    </div>
  );
}
