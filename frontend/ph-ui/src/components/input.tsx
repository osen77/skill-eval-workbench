import * as React from "react";
import { cn } from "../lib/cn";

/** Shared field-group styles (label / hint / error), mirror of Vue ui/Input.vue. */
export const fieldLabelClass = "text-sm font-bold text-(--text-primary)";
export const fieldHintClass = "text-sm text-(--text-secondary)";
export const fieldErrorClass = cn(
  "px-4 py-2 rounded-md text-sm text-(--error-color) bg-(--bg-error-light)",
  "border-hairline border-(--error-color)/40"
);

export const inputControlClass = cn(
  "h-10 w-full min-w-0 box-border rounded-lg border-hairline border-(--control-border-color)",
  "bg-transparent px-2.5 py-1 text-base text-(--text-primary) transition-colors outline-none",
  "placeholder:text-(--text-tertiary) focus-visible:border-(--focus-ring) focus-visible:ring-3 focus-visible:ring-(--focus-ring)/50",
  "disabled:pointer-events-none disabled:cursor-not-allowed disabled:bg-(--bg-tertiary) disabled:opacity-50",
  "aria-invalid:border-(--error-color) aria-invalid:ring-3 aria-invalid:ring-(--error-color)/20 md:text-sm"
);

/** `size="sm"` override: Select sm metrics (28px, text-xs, px-2.5) for compact rows. */
export const inputControlSmClass = "h-7 text-xs md:text-xs";

export type InputSize = "md" | "sm";

export interface InputProps extends Omit<React.ComponentProps<"input">, "size"> {
  label?: string;
  hint?: string;
  error?: string;
  /** Right-side adornment rendered inside the field (Vue `right` slot). */
  right?: React.ReactNode;
  /** `md` 40px (default) / `sm` 28px, same scale as Select `size`. */
  size?: InputSize;
}

function Input({ className, label, hint, error, right, id, size = "md", ...props }: InputProps) {
  const generatedId = React.useId();
  const inputId = id || generatedId;
  const hintId = hint ? `${inputId}-hint` : undefined;
  const errorId = error ? `${inputId}-error` : undefined;
  const describedBy = [errorId, hintId].filter(Boolean).join(" ") || undefined;

  return (
    <div className="flex flex-col gap-1">
      {label && (
        <label htmlFor={inputId} className={fieldLabelClass}>
          {label}
        </label>
      )}
      <div className="relative">
        <input
          id={inputId}
          data-slot="input"
          className={cn(inputControlClass, size === "sm" && inputControlSmClass, className)}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          {...props}
        />
        {right && (
          <div className="absolute right-2 top-1/2 -translate-y-1/2 inline-flex items-center">
            {right}
          </div>
        )}
      </div>
      {hint && (
        <div id={hintId} className={fieldHintClass}>
          {hint}
        </div>
      )}
      {error && (
        <div id={errorId} className={fieldErrorClass}>
          {error}
        </div>
      )}
    </div>
  );
}

export { Input };
