import * as React from "react";
import { Popover as BasePopover } from "@base-ui/react/popover";
import { cn } from "../lib/cn";
import { getOverlayRoot, overlayLayers } from "../overlay";

interface PopoverContextValue {
  actionsRef: React.RefObject<BasePopover.Root.Actions | null>;
  portalOwner: React.MutableRefObject<string | undefined>;
  focusOutside: React.MutableRefObject<((event: FocusEvent) => void) | undefined>;
  anchor: React.MutableRefObject<React.ComponentProps<typeof BasePopover.Positioner>["anchor"] | undefined>;
  open: React.MutableRefObject<boolean>;
  rootId: string;
}
const PopoverContext = React.createContext<PopoverContextValue | null>(null);

function anchorContains(anchor: PopoverContextValue["anchor"]["current"], target: Element | null) {
  if (!anchor || !target) return false;
  const value = typeof anchor === "function" ? anchor() : "current" in anchor ? anchor.current : anchor;
  return value instanceof Element && (value === target || value.contains(target));
}

export interface PopoverProps extends React.ComponentProps<typeof BasePopover.Root> {}

function Popover({ children, onOpenChange, ...props }: PopoverProps) {
  const actionsRef = React.useRef<BasePopover.Root.Actions>(null);
  const rootId = React.useId();
  const portalOwner = React.useRef<string | undefined>(undefined);
  const focusOutside = React.useRef<((event: FocusEvent) => void) | undefined>(undefined);
  const anchorRef = React.useRef<React.ComponentProps<typeof BasePopover.Positioner>["anchor"] | undefined>(undefined);
  const openRef = React.useRef(props.open ?? false);
  const context = React.useMemo(() => ({ actionsRef, portalOwner, focusOutside, anchor: anchorRef, open: openRef, rootId }), [rootId]);
  if (props.open !== undefined) openRef.current = props.open;
  return (
    <BasePopover.Root
      {...props}
      actionsRef={actionsRef}
      onOpenChange={(open, details) => {
        openRef.current = open;
        if (!open) {
          if (details.reason === "outside-press" && portalOwner.current) {
            const target = details.event.target as Element | null;
            if (target?.closest?.(`[data-portal-owner="${portalOwner.current}"]`)) {
              details.cancel();
              return;
            }
          }
          if (details.reason === "focus-out") {
            const relatedTarget = (details.event as FocusEvent).relatedTarget as Element | null;
            if (
              anchorContains(anchorRef.current, relatedTarget) ||
              (portalOwner.current && relatedTarget?.closest?.(`[data-portal-owner="${portalOwner.current}"]`))
            ) {
              details.cancel();
              return;
            }
            if (focusOutside.current) {
              const focusEvent = new FocusEvent("focusout", {
                bubbles: true,
                cancelable: true,
                relatedTarget,
              });
              focusOutside.current(focusEvent);
              if (focusEvent.defaultPrevented) {
                details.cancel();
                return;
              }
            }
          }
        }
        onOpenChange?.(open, details);
      }}
    >
      <PopoverContext.Provider value={context}>{children as React.ReactNode}</PopoverContext.Provider>
    </BasePopover.Root>
  );
}

function PopoverTrigger(props: React.ComponentProps<typeof BasePopover.Trigger>) {
  const { children, render, ...triggerProps } = props;
  const child = React.Children.count(children) === 1 ? React.Children.only(children) : null;
  return (
    <BasePopover.Trigger
      {...triggerProps}
      render={render ?? (React.isValidElement(child) ? child : undefined)}
    >
      {render || !React.isValidElement(child) ? children : null}
    </BasePopover.Trigger>
  );
}

type PopupProps = React.ComponentProps<typeof BasePopover.Popup>;
type PositionerProps = React.ComponentProps<typeof BasePopover.Positioner>;
type PopoverPositionProps = Pick<PositionerProps,
  | "anchor"
  | "positionMethod"
  | "side"
  | "sideOffset"
  | "align"
  | "alignOffset"
  | "collisionBoundary"
  | "collisionPadding"
  | "sticky"
  | "arrowPadding"
  | "disableAnchorTracking"
  | "collisionAvoidance"
>;

export interface PopoverContentProps
  extends Omit<PopupProps, "children" | "className" | "style" | "initialFocus" | "finalFocus">,
    PopoverPositionProps {
  zIndex?: number | string;
  portalOwner?: string;
  outsideFrames?: HTMLIFrameElement[];
  className?: string;
  style?: React.CSSProperties;
  children?: React.ReactNode;
  onOpenAutoFocus?: (event: Event) => void;
  onFocusOutside?: (event: FocusEvent) => void;
  onCloseAutoFocus?: (event: Event) => void;
}

function PopoverContent({
  className,
  align = "end",
  sideOffset = 6,
  collisionPadding = 8,
  zIndex = overlayLayers.dropdown,
  style,
  portalOwner,
  outsideFrames,
  onOpenAutoFocus,
  onFocusOutside,
  onCloseAutoFocus,
  children,
  anchor,
  positionMethod,
  side,
  alignOffset,
  collisionBoundary,
  sticky,
  arrowPadding,
  disableAnchorTracking,
  collisionAvoidance,
  ...popupProps
}: PopoverContentProps) {
  const context = React.useContext(PopoverContext);
  const frameDocs = React.useRef(new Map<HTMLIFrameElement, Document>());

  React.useEffect(() => {
    if (!context) return;
    context.portalOwner.current = portalOwner;
    context.focusOutside.current = onFocusOutside;
    context.anchor.current = anchor;
    return () => {
      if (context.portalOwner.current === portalOwner) context.portalOwner.current = undefined;
      if (context.focusOutside.current === onFocusOutside) context.focusOutside.current = undefined;
      if (context.anchor.current === anchor) context.anchor.current = undefined;
    };
  }, [context, portalOwner, onFocusOutside, anchor]);

  React.useEffect(() => {
    if (!context) return;
    const docs = frameDocs.current;
    const handlers = new Map<HTMLIFrameElement, () => void>();
    const bindDoc = (frame: HTMLIFrameElement) => {
      const current = docs.get(frame);
      const doc = frame.contentDocument;
      if (current === doc) return;
      if (current) current.removeEventListener("pointerdown", close, true);
      if (doc) {
        docs.set(frame, doc);
        doc.addEventListener("pointerdown", close, true);
      } else docs.delete(frame);
    };
    const close = () => {
      if (context.open.current) context.actionsRef.current?.close();
    };
    for (const frame of outsideFrames ?? []) {
      const handler = () => bindDoc(frame);
      handlers.set(frame, handler);
      frame.addEventListener("load", handler);
      bindDoc(frame);
    }
    return () => {
      for (const [frame, handler] of handlers) {
        frame.removeEventListener("load", handler);
        const doc = docs.get(frame);
        if (doc) doc.removeEventListener("pointerdown", close, true);
        docs.delete(frame);
      }
    };
  }, [context, outsideFrames]);

  const initialFocus = () => {
    const event = new Event("openAutoFocus", { cancelable: true });
    onOpenAutoFocus?.(event);
    return event.defaultPrevented ? false : true;
  };
  const finalFocus = () => {
    const event = new Event("closeAutoFocus", { cancelable: true });
    onCloseAutoFocus?.(event);
    // Base UI reads `finalFocus` as `returnFocus`: `undefined` means "return nowhere", so the default must be `true` (back to the trigger).
    return !event.defaultPrevented;
  };
  return (
    <BasePopover.Portal container={typeof document === "undefined" ? undefined : getOverlayRoot()}>
      <BasePopover.Positioner
        anchor={anchor}
        positionMethod={positionMethod}
        side={side}
        align={align}
        sideOffset={sideOffset}
        alignOffset={alignOffset}
        collisionBoundary={collisionBoundary}
        collisionPadding={collisionPadding}
        sticky={sticky}
        arrowPadding={arrowPadding}
        disableAnchorTracking={disableAnchorTracking}
        collisionAvoidance={collisionAvoidance}
        style={{ zIndex: zIndex as React.CSSProperties["zIndex"] }}
      >
        <BasePopover.Popup
          {...popupProps}
          data-slot="popover-content"
          data-popover-root={context?.rootId}
          data-portal-owner={portalOwner || undefined}
          initialFocus={initialFocus}
          finalFocus={finalFocus}
          style={{ zIndex: zIndex as React.CSSProperties["zIndex"], pointerEvents: "auto", ...style }}
          className={cn(
            "grid min-w-40 max-h-(--available-height) overflow-y-auto p-1.25 pointer-events-auto",
            "floating-material text-(--text-primary)",
            "outline-none focus-visible:ring-3 focus-visible:ring-(--focus-ring)/50",
            "data-starting-style:animate-in data-starting-style:fade-in-0 data-starting-style:zoom-in-95 data-starting-style:duration-200",
            "data-ending-style:animate-out data-ending-style:fade-out-0 data-ending-style:duration-150",
            "[&>button]:rounded-(--floating-item-radius) [&>button]:border-0 [&>button]:bg-transparent [&>button]:px-3 [&>button]:py-2",
            "[&>button]:text-left [&>button]:text-sm [&>button]:text-inherit [&>button]:cursor-pointer",
            "[&>button]:transition-[background-color] [&>button]:duration-(--dur-hover) [&>button]:ease-out-strong",
            "[&>button:hover]:bg-[color-mix(in_srgb,var(--text-primary)_6%,transparent)]",
            "[&>button.is-danger]:text-(--danger-color)",
            className
          )}
        >
          {children}
        </BasePopover.Popup>
      </BasePopover.Positioner>
    </BasePopover.Portal>
  );
}

export { Popover, PopoverTrigger, PopoverContent };
