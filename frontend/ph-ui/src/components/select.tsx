import * as React from "react";
import { createPortal } from "react-dom";
import { cn } from "../lib/cn";
import { getOverlayRoot, overlayLayers } from "../overlay";
import { Icon, type IconName } from "./icon";

export interface SelectOption {
  value: string;
  label: string;
  /** Optional group: a non-interactive group header renders where it changes. */
  group?: string;
  /** Shown but not selectable: click and keyboard skip it (native `<option disabled>`). */
  disabled?: boolean;
  /** Hover hint on the option (native `<option title>`), e.g. why it is disabled. */
  title?: string;
}

export interface SelectProps {
  value: string;
  onValueChange: (value: string) => void;
  options: SelectOption[];
  placeholder?: string;
  disabled?: boolean;
  fullWidth?: boolean;
  size?: "md" | "sm";
  /**
   * `ghost`: borderless trigger for toolbars / composer rows (same height as
   * the sized control, hover surface only). Dropdown is unchanged.
   */
  variant?: "default" | "ghost";
  /** Optional leading icon inside the trigger (e.g. folder / sparkles). */
  leadingIcon?: IconName;
  /** Drop the trailing chevron (toolbar triggers that already read as a pick). */
  hideChevron?: boolean;
  /**
   * Listbox minimum width in px. By default the listbox matches the trigger;
   * compact / ghost triggers should pass a floor so long labels stay legible.
   */
  dropdownMinWidth?: number;
  /** Native tooltip on the trigger (e.g. why it is disabled). */
  title?: string;
  ariaLabel?: string;
  ariaLabelledby?: string;
  className?: string;
  /** Whitelist id to prevent closing an ancestor popover with portalOwner */
  portalOwner?: string;
}

const VIEWPORT_MARGIN = 8;
const DROPDOWN_OFFSET = 6;
const DROPDOWN_MAX_HEIGHT = 380;

/** Next selectable index from `from` stepping by `direction` (wrapping), or -1 if none. */
function findEnabledIndex(options: SelectOption[], from: number, direction: 1 | -1): number {
  const count = options.length;
  for (let step = 0; step < count; step += 1) {
    const index = (((from + direction * step) % count) + count) % count;
    if (!options[index].disabled) return index;
  }
  return -1;
}

/**
 * Port of Vue ui/Select.vue: combobox trigger (40px control height) + fixed
 * positioned listbox portaled to the overlay root at z 19000 — the innermost
 * interactive layer must beat any host (modal / detail sheet / dispatch
 * popover) while staying under toasts. Do NOT let it follow var(--z-modal).
 */
export function Select({
  value,
  onValueChange,
  options,
  placeholder = "",
  disabled = false,
  fullWidth = true,
  size = "md",
  variant = "default",
  leadingIcon,
  hideChevron = false,
  dropdownMinWidth,
  title,
  ariaLabel,
  ariaLabelledby,
  className,
  portalOwner,
}: SelectProps) {
  const selectId = React.useId();
  const listboxId = `${selectId}-listbox`;
  const [open, setOpen] = React.useState(false);
  const [highlighted, setHighlighted] = React.useState(-1);
  const [dropdownStyle, setDropdownStyle] = React.useState<React.CSSProperties>({});
  const triggerRef = React.useRef<HTMLButtonElement | null>(null);
  const dropdownRef = React.useRef<HTMLDivElement | null>(null);

  const isOpen = open && !disabled;
  const selectedIndex = options.findIndex((option) => option.value === value);
  const selected = selectedIndex >= 0 ? options[selectedIndex] : undefined;
  const displayText = selected?.label ?? placeholder;
  const isPlaceholder = !selected && Boolean(placeholder);
  const resolvedHighlighted =
    highlighted >= 0
      ? highlighted
      : selectedIndex >= 0 && !options[selectedIndex].disabled
        ? selectedIndex
        : findEnabledIndex(options, 0, 1);
  // Resolved once per open: a modal <dialog> opened since last time needs its own root.
  const overlayRoot = React.useMemo(() => (isOpen ? getOverlayRoot() : null), [isOpen]);

  const updateDropdownStyle = React.useCallback(() => {
    const el = triggerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const viewportWidth = window.innerWidth;
    const viewportHeight = window.innerHeight;
    const width = Math.min(
      Math.max(rect.width, dropdownMinWidth ?? 0),
      Math.max(0, viewportWidth - VIEWPORT_MARGIN * 2)
    );
    const left = Math.min(
      Math.max(rect.left, VIEWPORT_MARGIN),
      Math.max(VIEWPORT_MARGIN, viewportWidth - width - VIEWPORT_MARGIN)
    );
    const spaceBelow = viewportHeight - rect.bottom - VIEWPORT_MARGIN - DROPDOWN_OFFSET;
    const spaceAbove = rect.top - VIEWPORT_MARGIN - DROPDOWN_OFFSET;
    const down = spaceBelow >= DROPDOWN_MAX_HEIGHT || spaceBelow >= spaceAbove;
    const maxHeight = Math.max(0, Math.min(DROPDOWN_MAX_HEIGHT, down ? spaceBelow : spaceAbove));
    setDropdownStyle(
      down
        ? { top: rect.bottom + DROPDOWN_OFFSET, left, width, maxHeight }
        : { bottom: viewportHeight - rect.top + DROPDOWN_OFFSET, left, width, maxHeight }
    );
  }, [dropdownMinWidth]);

  React.useEffect(() => {
    if (!isOpen) {
      setHighlighted(-1);
      return;
    }
    updateDropdownStyle();
    const onOutside = (event: PointerEvent) => {
      const path = event.composedPath();
      if (triggerRef.current && path.includes(triggerRef.current)) return;
      if (dropdownRef.current && path.includes(dropdownRef.current)) return;
      setOpen(false);
    };
    document.addEventListener("pointerdown", onOutside, true);
    window.addEventListener("resize", updateDropdownStyle);
    window.addEventListener("scroll", updateDropdownStyle, true);
    return () => {
      document.removeEventListener("pointerdown", onOutside, true);
      window.removeEventListener("resize", updateDropdownStyle);
      window.removeEventListener("scroll", updateDropdownStyle, true);
    };
  }, [isOpen, updateDropdownStyle]);

  const commitSelection = (index: number) => {
    const next = options[index];
    if (!next || next.disabled) return;
    onValueChange(next.value);
    setOpen(false);
    setHighlighted(index);
  };

  const moveHighlight = (direction: 1 | -1) => {
    if (!options.length) return;
    const next = findEnabledIndex(options, resolvedHighlighted + direction, direction);
    if (next < 0) return;
    setHighlighted(next);
    requestAnimationFrame(() => {
      document.getElementById(`${selectId}-option-${next}`)?.scrollIntoView({ block: "nearest" });
    });
  };

  const onKeyDown = (event: React.KeyboardEvent) => {
    if (disabled) return;
    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        if (!isOpen) setOpen(true);
        else moveHighlight(1);
        return;
      case "ArrowUp":
        event.preventDefault();
        if (!isOpen) setOpen(true);
        else moveHighlight(-1);
        return;
      case "Home":
        if (!isOpen || !options.length) return;
        event.preventDefault();
        setHighlighted(findEnabledIndex(options, 0, 1));
        return;
      case "End":
        if (!isOpen || !options.length) return;
        event.preventDefault();
        setHighlighted(findEnabledIndex(options, options.length - 1, -1));
        return;
      case "Enter":
      case " ":
        event.preventDefault();
        if (!isOpen) setOpen(true);
        else if (resolvedHighlighted >= 0) commitSelection(resolvedHighlighted);
        return;
      case "Escape":
        if (!isOpen) return;
        event.preventDefault();
        event.stopPropagation();
        setOpen(false);
        return;
      case "Tab":
        setOpen(false);
        return;
    }
  };

  return (
    <div className={cn("relative inline-flex items-center", fullWidth && "w-full", className)}>
      <button
        id={selectId}
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-expanded={isOpen}
        aria-controls={listboxId}
        aria-haspopup="listbox"
        aria-label={ariaLabel || undefined}
        aria-labelledby={ariaLabelledby || undefined}
        title={title}
        disabled={disabled}
        onClick={() => !disabled && setOpen((prev) => !prev)}
        onKeyDown={onKeyDown}
        data-slot="select-trigger"
        data-variant={variant}
        data-portal-owner={portalOwner || undefined}
        className={cn(
          "inline-flex w-full items-center justify-between gap-2 box-border appearance-none",
          "rounded-lg text-left cursor-pointer focus-visible:ring-3 focus-visible:ring-(--focus-ring)/50",
          "font-medium",
          size === "sm" ? "h-7 px-2.5 text-xs" : "h-10 px-3 text-sm",
          "transition-[border-color,box-shadow,background-color,color] duration-(--dur-press) ease-out-strong",
          "outline-none",
          "disabled:opacity-60 disabled:cursor-not-allowed",
          variant === "ghost"
            ? cn(
                "border-0 bg-transparent text-(--text-secondary)",
                "hover:enabled:bg-(--hover-bg) hover:enabled:text-(--text-primary)",
                "aria-expanded:bg-(--hover-bg) aria-expanded:text-(--text-primary)"
              )
            : cn(
                "border-hairline border-(--control-border-color) bg-(--bg-primary) text-(--text-primary)",
                size !== "sm" && "shadow-(--shadow)",
                "hover:enabled:border-(--border-hover)",
                "focus:shadow-[var(--shadow),0_0_0_3px_var(--primary-10)] focus:border-(--primary-color)",
                "aria-expanded:border-(--primary-color) aria-expanded:shadow-[var(--shadow),0_0_0_3px_var(--primary-10)]"
              )
        )}
      >
        {leadingIcon && (
          <Icon name={leadingIcon} size={size === "sm" ? 14 : 16} className="shrink-0" />
        )}
        <span
          className={cn(
            "min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap",
            isPlaceholder && "text-(--text-tertiary)"
          )}
        >
          {displayText}
        </span>
        {!hideChevron && (
          <span
            aria-hidden="true"
            className={cn(
              "inline-flex shrink-0 text-(--text-secondary)",
              "transition-transform duration-(--dur-hover) ease-out-strong",
              isOpen && "rotate-180"
            )}
          >
            <Icon name="expand_more" size={16} />
          </span>
        )}
      </button>
      {isOpen &&
        overlayRoot &&
        createPortal(
          <div
            id={listboxId}
            ref={dropdownRef}
            role="listbox"
            data-slot="select-dropdown"
            data-portal-owner={portalOwner || undefined}
            onWheel={(e) => e.stopPropagation()}
            style={{
              ...dropdownStyle,
              position: "fixed",
              zIndex: overlayLayers.selectDropdown,
              pointerEvents: "auto",
            }}
            className={cn(
              "flex flex-col gap-0.5 overflow-y-auto overscroll-contain p-1.25 pointer-events-auto",
              "floating-material"
            )}
          >
            {options.map((option, index) => (
              <React.Fragment key={option.value}>
                {option.group && option.group !== options[index - 1]?.group && (
                  <div
                    aria-hidden="true"
                    className="shrink-0 px-3 pt-1.5 pb-0.5 text-xs font-medium uppercase tracking-[0.04em] text-(--text-quaternary)"
                  >
                    {option.group}
                  </div>
                )}
                <button
                  id={`${selectId}-option-${index}`}
                  type="button"
                  role="option"
                  aria-selected={option.value === value}
                  aria-disabled={option.disabled || undefined}
                  title={option.title}
                  onMouseEnter={() => !option.disabled && setHighlighted(index)}
                  onClick={() => commitSelection(index)}
                  className={cn(
                    "flex min-h-[38px] shrink-0 items-center box-border px-3 py-2",
                    "rounded-(--floating-item-radius) border-hairline border-transparent bg-transparent text-left cursor-pointer",
                    "text-sm font-medium text-(--text-primary) break-words [overflow-wrap:anywhere]",
                    "transition-[background-color,border-color] duration-(--dur-press) ease-out-strong",
                    index === resolvedHighlighted &&
                      "bg-[color-mix(in_srgb,var(--text-primary)_6%,transparent)]",
                    option.value === value && "border-(--primary-30) bg-(--primary-10) font-bold",
                    option.disabled && "cursor-not-allowed opacity-40"
                  )}
                >
                  {option.label}
                </button>
              </React.Fragment>
            ))}
          </div>,
          overlayRoot
        )}
    </div>
  );
}
