import * as React from "react";
import { cn } from "../lib/cn";
import {
  fieldErrorClass,
  fieldHintClass,
  fieldLabelClass,
  inputControlClass,
  type InputSize,
} from "./input";

export interface TextareaProps extends React.ComponentProps<"textarea"> {
  label?: string;
  hint?: string;
  error?: string;
  /** `md` (default, min 96px) / `sm`: Select sm type scale, one 28px row minimum. */
  size?: InputSize;
}

/** Mirror of Vue ui/Textarea.vue (min-height 96px, vertical resize). */
function Textarea({
  className,
  label,
  hint,
  error,
  id,
  "aria-describedby": ariaDescribedby,
  size = "md",
  ...props
}: TextareaProps) {
  const generatedId = React.useId();
  const textareaId = id || generatedId;
  const hintId = hint ? `${textareaId}-hint` : undefined;
  const errorId = error ? `${textareaId}-error` : undefined;
  const externalIds =
    typeof ariaDescribedby === "string"
      ? ariaDescribedby.trim().split(/\s+/).filter(Boolean)
      : [];
  const describedBy =
    [...new Set([...externalIds, errorId, hintId].filter((v): v is string => Boolean(v)))].join(
      " "
    ) || undefined;

  return (
    <div className="flex flex-col gap-1">
      {label && (
        <label htmlFor={textareaId} className={fieldLabelClass}>
          {label}
        </label>
      )}
      <textarea
        id={textareaId}
        data-slot="textarea"
        className={cn(
          inputControlClass,
          "flex field-sizing-content min-h-24 resize-y px-2.5 py-2 leading-normal",
          size === "sm" && "min-h-7 py-1 text-xs md:text-xs",
          className
        )}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        {...props}
      />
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

export { Textarea };
