import { Toaster as SonnerToaster } from "sonner";

/** Themed toast host (mount once, near the app root). */
export function Toaster() {
  return (
    <SonnerToaster
      position="top-right"
      toastOptions={{
        classNames: {
          toast: "bg-popover text-popover-foreground border border-border shadow-lg rounded-lg",
          description: "text-muted-foreground",
        },
      }}
    />
  );
}
