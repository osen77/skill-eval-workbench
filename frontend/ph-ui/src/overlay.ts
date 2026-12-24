/**
 * Overlay z-index ledger.
 *
 * Stable layer contracts:
 * - --z-dropdown 1000, --z-modal (2000 mobile / 15000 desktop via media
 *   query), --z-notification 20000.
 * - Component-level constants: Select/DateTimePicker dropdown 19000,
 *   task board card menus 1200, comment/task detail sheets 11000,
 *   schedule popover 11500, share popover 16000, fullscreen layers
 *   (#editor-container 9998 / #previewer 9999 / nav 10001 / context menu
 *   10002 / search palette 10050).
 *
 * shadcn's default `z-50` is never a final value here — every portal layer
 * must pick a slot from this table so overlay ordering remains predictable.
 */
export const overlayLayers = {
  /** BasePopover default / --z-dropdown. */
  dropdown: 1000,
  /** Menus that must clear sticky cards (task board sort/filter menus). */
  cardMenu: 1200,
  /** --z-modal below 737px (kept under the mobile fixed topbar at 10000). */
  modalMobile: 2000,
  /** Legacy fullscreen editor container. */
  editorContainer: 9998,
  /** Legacy previewer / shell. */
  previewer: 9999,
  /** Multiple selection floating toolbar (desktop/mobile). */
  selectionToolbar: 9995,
  /** Mobile file-selection bar / fixed topbars. */
  mobileChrome: 10000,
  /** Desktop sidebar nav. */
  desktopNav: 10001,
  /** Context menu. */
  contextMenu: 10002,
  /** Search palette. */
  searchPalette: 10050,
  /** Search palette popovers (e.g. types overflow dropdown menu, must clear search palette 10050). */
  searchMoreMenu: 10060,
  /** Comment panel / task & hub detail sheets. */
  detailSheet: 11000,
  /** Popovers hosted inside a detail sheet (e.g. schedule picker). */
  sheetPopover: 11500,
  /** Dedicated feedback request detail sheet (must clear board sheet popover 11500). */
  feedbackDetailSheet: 11600,
  /** --z-modal at >=737px (must cover desktop nav 10001). */
  modalDesktop: 15000,
  /** Share popover / dispatch fullscreen layer. */
  sharePopover: 16000,
  /** Dispatch backdrop; kept above desktop navigation and below its panel. */
  dispatchBackdrop: 10010,
  /** Dispatch panel; must clear its backdrop and remain below select dropdowns. */
  dispatchPanel: 10011,
  /**
   * Select / DateTimePicker dropdowns: innermost interactive layer, must
   * beat any host (modal, dispatch panel, detail sheet 11000) while
   * staying under toasts.
   */
  selectDropdown: 19000,
  /** 主应用图片预览，覆盖任务和评论详情。 */
  imageLightbox: 20000,
  /** Embedded Canvas iframe promoted while its child image preview is open. */
  /** Popovers anchored in the sidebar; must clear the mobile drawer nav (99999). */
  sidebarPopover: 100000,
  canvasPreviewHost: 100001,
  /** Mobile FileMenuSheet scrim (Vue mobile.css .file-menu-overlay). */
  fileMenuOverlay: 100002,
  /** Error issue report feedback modal (promoted above notification layer 100003). */
  reportIssueModal: 100004,
  /**
   * Toasts / notifications. NOT the CSS token --z-notification (20000):
   * the Vue app force-raises the vue-toastification container to 100003
   * (base.css `body > div[style*="z-index: 9990"] { z-index: 100003 }`)
   * so a toast fired from inside a mobile FileMenuSheet (100002) stays
   * readable — e.g. copying a share link from the sheet. React aligns
   * with the REAL rendered value, not the stale token.
   */
  notification: 100003,
} as const;

export type OverlayLayerName = keyof typeof overlayLayers;

/**
 * Responsive modal z-index. Prefer this CSS var over the numeric
 * modalMobile/modalDesktop values so the 736px breakpoint switch remains in
 * CSS without JS media queries.
 */
export const MODAL_Z_INDEX = "var(--z-modal)";

const OVERLAY_ROOT_ID = "ph-overlay-root";
/** Marks every overlay root (the body one and the per-dialog ones) for hosts and QA. */
export const OVERLAY_ROOT_ATTRIBUTE = "data-ph-overlay-root";

function createOverlayRoot(): HTMLElement {
  const root = document.createElement("div");
  root.setAttribute(OVERLAY_ROOT_ATTRIBUTE, "");
  return root;
}

function isModalDialog(dialog: HTMLDialogElement): boolean {
  try {
    return dialog.matches(":modal");
  } catch {
    // Engines without :modal: keep the body root, as before.
    return false;
  }
}

/**
 * The modal <dialog> currently on top of the top layer. Lower modals are
 * inert, so the one holding focus is the top; otherwise the last open modal
 * in document order (nested dialogs come after their parents).
 */
function topModalDialog(): HTMLDialogElement | null {
  const modals = Array.from(document.querySelectorAll<HTMLDialogElement>("dialog[open]")).filter(
    isModalDialog
  );
  if (!modals.length) return null;
  const active = document.activeElement;
  const focused = active ? modals.filter((dialog) => dialog.contains(active)) : [];
  return focused.length ? focused[focused.length - 1] : modals[modals.length - 1];
}

/**
 * Unified portal container for Modal / Sheet / Popover / Select dropdowns.
 * All floating UI mounts under one root so DOM order stays predictable and
 * QA/tests have a single place to look for portaled content.
 *
 * A modal <dialog> opened with showModal() sits in the browser top layer:
 * anything portaled to <body> renders underneath it and cannot be clicked.
 * While one is open the root lives inside the top modal dialog instead.
 * Callers must ask again each time they open, not cache the element.
 */
export function getOverlayRoot(): HTMLElement {
  const dialog = topModalDialog();
  if (dialog) {
    let dialogRoot = Array.from(dialog.children).find(
      (child): child is HTMLElement =>
        child instanceof HTMLElement && child.hasAttribute(OVERLAY_ROOT_ATTRIBUTE)
    );
    if (!dialogRoot) {
      dialogRoot = createOverlayRoot();
      // No box of its own, so the dialog's flex/grid layout and gaps stay as they were.
      dialogRoot.style.display = "contents";
      dialog.appendChild(dialogRoot);
    }
    return dialogRoot;
  }
  let root = document.getElementById(OVERLAY_ROOT_ID);
  if (!root) {
    root = createOverlayRoot();
    root.id = OVERLAY_ROOT_ID;
    document.body.appendChild(root);
  }
  return root;
}
