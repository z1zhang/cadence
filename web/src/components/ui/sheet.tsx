import * as React from "react";
import * as SheetPrimitive from "@radix-ui/react-dialog";
import { XIcon } from "lucide-react";

import { cn } from "@/lib/util";

const Sheet = SheetPrimitive.Root;
const SheetTrigger = SheetPrimitive.Trigger;
const SheetClose = SheetPrimitive.Close;

function clampDrawerWidth(next: number, minWidth: number, maxWidth?: number) {
  if (typeof window === "undefined") return next;
  const viewportMax = Math.max(0, window.innerWidth - 16);
  const min = Math.min(minWidth, viewportMax);
  const max = Math.max(min, Math.min(maxWidth ?? viewportMax, viewportMax));
  return Math.min(max, Math.max(min, next));
}

function SheetContent({
  className,
  children,
  side = "left",
  resizable = false,
  resizeLabel = "Resize drawer",
  minWidth = 360,
  maxWidth,
  style,
  ...props
}: React.ComponentProps<typeof SheetPrimitive.Content> & {
  side?: "left" | "right";
  resizable?: boolean;
  resizeLabel?: string;
  minWidth?: number;
  maxWidth?: number;
}) {
  const [width, setWidth] = React.useState<number | null>(null);
  const contentRef = React.useRef<HTMLDivElement>(null);
  const dragRef = React.useRef<{ startX: number; startWidth: number } | null>(null);

  React.useEffect(() => {
    if (!resizable) return;
    const onResize = () => {
      setWidth((current) =>
        current === null ? current : clampDrawerWidth(current, minWidth, maxWidth),
      );
    };
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, [resizable, minWidth, maxWidth]);

  const applyWidth = (next: number) => {
    setWidth(clampDrawerWidth(next, minWidth, maxWidth));
  };

  const startResize = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.pointerType === "mouse" && event.button !== 0) return;
    const content = contentRef.current;
    if (!content) return;
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    dragRef.current = {
      startX: event.clientX,
      startWidth: content.getBoundingClientRect().width,
    };
  };

  const resize = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    applyWidth(drag.startWidth + drag.startX - event.clientX);
  };

  const finishResize = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!dragRef.current) return;
    dragRef.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  };

  const handleResizeKey = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    const content = contentRef.current;
    const current = width ?? content?.getBoundingClientRect().width ?? 0;
    applyWidth(current + (event.key === "ArrowLeft" ? 24 : -24));
  };

  return (
    <SheetPrimitive.Portal>
      <SheetPrimitive.Overlay
        className="data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 fixed inset-0 z-50 bg-black/50"
      />
      <SheetPrimitive.Content
        ref={contentRef}
        tabIndex={-1}
        onOpenAutoFocus={(event) => {
          // Radix focuses the first focusable control by default. Prefer the
          // dialog container so opening a drawer does not visibly select a
          // random action button (and Tab still reaches the first control).
          event.preventDefault();
          contentRef.current?.focus({ preventScroll: true });
        }}
        className={cn(
          "bg-background data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:duration-300 data-[state=open]:duration-500 fixed inset-y-0 z-50 flex h-full w-64 shadow-lg transition ease-in-out focus:outline-none",
          side === "left" &&
            "left-0 border-r data-[state=closed]:slide-out-to-left data-[state=open]:slide-in-from-left",
          side === "right" &&
            "right-0 border-l data-[state=closed]:slide-out-to-right data-[state=open]:slide-in-from-right",
          className,
        )}
        style={width === null ? style : { ...style, width, maxWidth: width }}
        {...props}
      >
        {children}
        {side === "right" && resizable ? (
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label={resizeLabel}
            tabIndex={0}
            className="group absolute inset-y-0 left-0 z-[60] flex w-2 cursor-col-resize touch-none items-center justify-center focus-visible:outline-none"
            onPointerDown={startResize}
            onPointerMove={resize}
            onPointerUp={finishResize}
            onPointerCancel={finishResize}
            onLostPointerCapture={finishResize}
            onKeyDown={handleResizeKey}
          >
            <div className="bg-border group-hover:bg-primary/60 group-focus-visible:bg-primary h-10 w-1 rounded-full opacity-40 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100" />
          </div>
        ) : null}
        <SheetPrimitive.Close className="ring-offset-background focus:ring-ring absolute top-4 right-4 rounded-xs opacity-70 transition-opacity hover:opacity-100 focus:ring-2 focus:ring-offset-2 focus:outline-hidden disabled:pointer-events-none">
          <XIcon className="size-4" />
          <span className="sr-only">Close</span>
        </SheetPrimitive.Close>
      </SheetPrimitive.Content>
    </SheetPrimitive.Portal>
  );
}

function SheetHeader({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      className={cn("flex flex-col gap-1 border-b px-4 py-4", className)}
      {...props}
    />
  );
}

function SheetTitle({ className, ...props }: React.ComponentProps<typeof SheetPrimitive.Title>) {
  return (
    <SheetPrimitive.Title
      className={cn("font-semibold leading-none", className)}
      {...props}
    />
  );
}

export { Sheet, SheetTrigger, SheetClose, SheetContent, SheetHeader, SheetTitle };
