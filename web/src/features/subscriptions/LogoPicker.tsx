import { useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { ImageIcon, SearchIcon, UploadIcon } from "lucide-react";
import { toast } from "sonner";

import { errorText, type IconSearchResult } from "@/lib/api-client";
import { useIconSearch } from "@/lib/datasources";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";

export interface LogoSelection {
  logo_url: string;
  logo_provider: string;
  logo_slug: string;
}

/**
 * Subscription logo picker: searches the workspace's active icon
 * source and stores the chosen icon with its provenance
 * (provider + slug). Without an enabled icon source the search reports
 * a clear 409 error pointing at settings.
 *
 * `inline` drops the label row so the control can sit beside the name
 * input; its box and buttons are h-9 so they line up with form inputs.
 */
export function LogoPicker({
  value,
  onChange,
  inline = false,
}: {
  value?: string;
  onChange: (selection: LogoSelection | null) => void;
  inline?: boolean;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [submitted, setSubmitted] = useState("");
  const [uploading, setUploading] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  // Local upload goes through POST /assets (multipart). The returned URL
  // is a same-origin path; logo_url accepts it as-is.
  const MAX_UPLOAD = 10 * 1024 * 1024;
  const ALLOWED_TYPES = [
    "image/png",
    "image/jpeg",
    "image/gif",
    "image/webp",
    "image/svg+xml",
  ];

  const uploadFile = async (file: File) => {
    // Fail fast with a precise reason instead of a generic server error.
    if (file.size > MAX_UPLOAD) {
      toast.error(
        t("logoPicker.uploadTooLarge", {
          size: file.size >= 1024 * 1024
            ? `${(file.size / 1024 / 1024).toFixed(1)} MB`
            : `${Math.round(file.size / 1024)} KB`,
        }),
      );
      return;
    }
    if (file.type && !ALLOWED_TYPES.includes(file.type)) {
      toast.error(t("logoPicker.uploadBadType"));
      return;
    }

    setUploading(true);
    try {
      const form = new FormData();
      form.append("file", file);
      const res = await fetch("/api/v1/assets", {
        method: "POST",
        body: form,
        credentials: "same-origin",
        headers: { "X-Requested-With": "XMLHttpRequest" },
      });
      if (res.status === 401) {
        toast.error(t("logoPicker.uploadSessionExpired"));
        return;
      }
      if (res.status === 404) {
        // The running API predates the asset endpoint.
        toast.error(t("logoPicker.uploadUnavailable"));
        return;
      }
      const body = (await res.json().catch(() => null)) as
        | { asset?: { url: string }; error?: { msg?: string; details?: Record<string, string> } }
        | null;
      if (!res.ok || !body?.asset) {
        const detail = body?.error?.details?.file ?? body?.error?.msg;
        throw new Error(detail ?? t("logoPicker.uploadFailed"));
      }
      onChange({ logo_url: body.asset.url, logo_provider: "", logo_slug: "" });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("logoPicker.uploadFailed"));
    } finally {
      setUploading(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  };

  const search = useIconSearch(submitted, open);
  // A workspace with no enabled icon source answers 409; that is a setup
  // step, not a failure, so point the user at the settings page.
  const noSource =
    (search.error as { error?: { code?: string } } | null)?.error?.code ===
    "data_source_not_configured";

  const submitSearch = () => {
    const next = query.trim();
    if (next) setSubmitted(next);
  };

  const pick = (icon: IconSearchResult) => {
    onChange({
      logo_url: icon.preview_url,
      logo_provider: icon.provider,
      logo_slug: icon.slug,
    });
    setOpen(false);
  };

  return (
    <div className={inline ? "flex items-center gap-2" : "flex flex-col gap-2"}>
      {inline ? null : <Label>{t("logoPicker.label")}</Label>}
      <div className="flex h-9 items-center gap-2">
        <div className="bg-muted flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-md border">
          {value ? (
            <img src={value} alt="" className="size-6 object-contain" />
          ) : (
            <ImageIcon className="text-muted-foreground size-4" aria-hidden />
          )}
        </div>
        <Button
          type="button"
          variant="outline"
          className="h-9"
          onClick={() => setOpen(true)}
        >
          {value ? t("logoPicker.change") : t("logoPicker.choose")}
        </Button>
        <Button
          type="button"
          variant="outline"
          className="h-9"
          disabled={uploading}
          onClick={() => fileRef.current?.click()}
        >
          <UploadIcon className="size-4" />
          {uploading ? t("logoPicker.uploading") : t("logoPicker.upload")}
        </Button>
        <input
          ref={fileRef}
          type="file"
          className="hidden"
          accept="image/png,image/jpeg,image/gif,image/webp,image/svg+xml"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) void uploadFile(file);
          }}
        />
        {value ? (
          <Button
            type="button"
            variant="ghost"
            className="h-9"
            onClick={() => onChange(null)}
          >
            {t("logoPicker.remove")}
          </Button>
        ) : null}
      </div>
      <p className="text-muted-foreground text-xs">{t("logoPicker.sizeHint")}</p>

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t("logoPicker.title")}</DialogTitle>
            <DialogDescription>{t("logoPicker.subtitle")}</DialogDescription>
          </DialogHeader>

          {/* No <form> here: this dialog is portalled but still inside the
              subscription form in the React tree, so a submit would bubble
              and save/create the subscription. */}
          <div className="flex gap-2">
            <div className="relative flex-1">
              <SearchIcon className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
              <Input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    submitSearch();
                  }
                }}
                placeholder={t("logoPicker.searchPlaceholder")}
                className="pl-8"
                aria-label={t("logoPicker.searchPlaceholder")}
              />
            </div>
            <Button type="button" disabled={query.trim() === ""} onClick={submitSearch}>
              {t("logoPicker.search")}
            </Button>
          </div>

          {search.isPending && submitted !== "" ? (
            <div className="grid grid-cols-4 gap-2">
              {Array.from({ length: 8 }).map((_, i) => (
                <Skeleton key={i} className="h-20 rounded-md" />
              ))}
            </div>
          ) : search.isError ? (
            <div className="flex flex-col items-center gap-3 rounded-md border border-dashed p-6 text-center">
              <p className="text-muted-foreground text-sm">
                {noSource ? t("logoPicker.noSource") : errorText(search.error)}
              </p>
              {noSource ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setOpen(false);
                    navigate("/settings");
                  }}
                >
                  {t("logoPicker.openSettings")}
                </Button>
              ) : null}
            </div>
          ) : !submitted ? (
            <p className="text-muted-foreground rounded-md border border-dashed p-6 text-center text-sm">
              {t("logoPicker.hint")}
            </p>
          ) : (search.data ?? []).length === 0 ? (
            <p className="text-muted-foreground rounded-md border border-dashed p-6 text-center text-sm">
              {t("logoPicker.empty")}
            </p>
          ) : (
            <div className="grid grid-cols-4 gap-2">
              {(search.data ?? []).map((icon) => (
                <Tooltip key={`${icon.provider}:${icon.slug}`}>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      className="hover:border-primary hover:bg-accent flex flex-col items-center gap-2 rounded-md border p-3 transition-colors"
                      onClick={() => pick(icon)}
                    >
                      <img src={icon.preview_url} alt="" className="size-7 object-contain" />
                      <span className="text-muted-foreground w-full truncate text-center text-[11px]">
                        {icon.name}
                      </span>
                    </button>
                  </TooltipTrigger>
                  <TooltipContent>{icon.name}</TooltipContent>
                </Tooltip>
              ))}
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}