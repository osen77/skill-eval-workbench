import { cn } from "../lib/cn";

export interface SpinnerProps {
  size?: number;
  className?: string;
}

/** Mirror of Vue ui/Spinner.vue: currentColor ring, border scales with size. */
export function Spinner({ size = 20, className }: SpinnerProps) {
  return (
    <span
      role="status"
      aria-live="polite"
      className={cn(
        "inline-block shrink-0 box-border animate-spin rounded-full border-solid",
        "border-current/25 border-t-current",
        className
      )}
      style={{
        width: size,
        height: size,
        borderWidth: Math.max(2, Math.round(size / 7)),
      }}
    />
  );
}
