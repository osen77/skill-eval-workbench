import * as React from "react";
import { Button as BaseButton } from "@base-ui/react/button";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "../lib/cn";
import { Spinner } from "./spinner";
import { Icon } from "./icon";

const buttonVariants = cva(
  cn(
    "group/button inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap",
    "rounded-lg border border-transparent bg-clip-padding text-sm font-medium leading-tight cursor-pointer select-none",
    "transition-[background-color,border-color,color] duration-(--dur-press) ease-out-strong outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-(--focus-ring) focus-visible:border-(--focus-ring) focus-visible:ring-3 focus-visible:ring-(--focus-ring)/50",
    "active:not-aria-[haspopup]:translate-y-px disabled:pointer-events-none disabled:opacity-50 data-disabled:pointer-events-none data-disabled:cursor-not-allowed data-disabled:opacity-50 aria-disabled:pointer-events-none aria-disabled:cursor-not-allowed aria-disabled:opacity-50",
    "aria-invalid:border-(--error-color) aria-invalid:ring-3 aria-invalid:ring-(--error-color)/20",
    "[&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4"
  ),
  {
    variants: {
      variant: {
        default: "bg-(--accent-color) text-(--accent-contrast) hover:bg-(--accent-hover)",
        outline: "border-(--border-color) bg-(--bg-secondary) hover:bg-(--bg-tertiary) hover:text-(--text-primary)",
        secondary: "bg-(--bg-tertiary) text-(--text-primary) hover:bg-(--bg-hover)",
        ghost: "text-(--text-secondary) hover:bg-(--bg-tertiary) hover:text-(--text-primary)",
        destructive: "bg-destructive text-white hover:bg-destructive/90",
        link: "text-(--accent-color) underline-offset-4 hover:underline",
      },
      size: {
        default: "h-8 px-2.5",
        xs: "h-6 gap-1 rounded-md px-2 text-xs [&_svg:not([class*='size-'])]:size-3",
        sm: "h-7 gap-1 rounded-lg px-2.5 text-[0.8rem] [&_svg:not([class*='size-'])]:size-3.5 text-xs",
        lg: "h-9 px-2.5",
        icon: "size-8",
      },
    },
    defaultVariants: { variant: "default", size: "default" },
  }
);

export interface ButtonProps
  extends Omit<React.ComponentProps<typeof BaseButton>, "className" | "children">,
    VariantProps<typeof buttonVariants> {
  loading?: boolean;
  className?: string;
  children?: React.ReactNode;
}

const Button = React.forwardRef<HTMLElement, ButtonProps>(function Button({
  className, variant, size, loading = false, disabled,
  nativeButton = true, type, children, ...props
}: ButtonProps, ref) {
  const content = loading
    ? React.Children.map(children, (child) => {
        if (React.isValidElement(child) && child.type === Icon) {
          return null;
        }
        return child;
      })
    : children;

  return (
    <BaseButton ref={ref} data-slot="button" nativeButton={nativeButton}
      type={nativeButton ? (type ?? "button") : undefined}
      className={cn(buttonVariants({ variant, size, className }))}
      disabled={disabled || loading} {...props}>
      {loading && <Spinner size={14} />}{content}
    </BaseButton>
  );
});

export { Button, buttonVariants };
