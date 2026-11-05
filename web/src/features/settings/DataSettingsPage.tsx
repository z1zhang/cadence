import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { DownloadIcon, FileJsonIcon, UploadIcon } from "lucide-react";

import { api, errorText } from "@/lib/api-client";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

type ImportCounts = {
  categories_new?: number;
  categories_matched?: number;
  methods_new?: number;
  methods_matched?: number;
  subscriptions?: number;
  charges?: number;
  refunds?: number;
};

// Data portability (plan §4.10, Task 15): full JSON export +
// transactional import with preview. Reference data matches by name;
// the financial core of payments is copied verbatim.
export function DataSettingsPage() {
  const { t } = useTranslation();
  const fileRef = useRef<HTMLInputElement>(null);
  const [fileName, setFileName] = useState("");
  const [payload, setPayload] = useState<string>("");
  const [preview, setPreview] = useState<ImportCounts | null>(null);

  const onFile = async (file: File) => {
    const text = await file.text();
    setPayload(text);
    setFileName(file.name);
    setPreview(null);
  };

  const doImport = useMutation({
    mutationFn: async (apply: boolean) => {
      const { data, error } = await api.POST("/import-export/import", {
        params: { query: { preview: !apply } },
        body: JSON.parse(payload) as never,
      });
      if (error) throw error;
      return data as { preview: boolean; counts: ImportCounts };
    },
    onSuccess: (data) => {
      if (data.preview) {
        setPreview(data.counts);
      } else {
        toast.success(t("dataSettings.imported"));
        setPreview(null);
        setPayload("");
        setFileName("");
        if (fileRef.current) fileRef.current.value = "";
      }
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const exportUrl = "/api/v1/import-export/export";

  const count = (n?: number) => (n ?? 0).toLocaleString();

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6">
      <PageHeader
        title={t("dataSettings.title")}
        description={t("dataSettings.subtitle")}
      />

      <Card>
        <CardHeader>
          <CardTitle>{t("dataSettings.export")}</CardTitle>
          <CardDescription>{t("dataSettings.exportDesc")}</CardDescription>
        </CardHeader>
        <CardContent>
          <a href={exportUrl} download>
            <Button variant="outline">
              <DownloadIcon />
              {t("dataSettings.download")}
            </Button>
          </a>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("dataSettings.import")}</CardTitle>
          <CardDescription>{t("dataSettings.importDesc")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <input
            ref={fileRef}
            type="file"
            accept="application/json,.json"
            className="hidden"
            onChange={(e) => {
              const file = e.target.files?.[0];
              if (file) void onFile(file);
            }}
          />
          <Button
            variant="outline"
            onClick={() => fileRef.current?.click()}
            disabled={doImport.isPending}
          >
            <UploadIcon />
            {fileName || t("dataSettings.pickFile")}
          </Button>

          {fileName && !preview && (
            <Button
              disabled={doImport.isPending}
              onClick={() => doImport.mutate(false)}
            >
              <FileJsonIcon />
              {t("dataSettings.preview")}
            </Button>
          )}

          {preview && (
            <div className="flex flex-col gap-3">
              <div className="rounded-md border p-3 text-sm">
                <div className="mb-2 font-medium">{t("dataSettings.previewTitle")}</div>
                <ul className="text-muted-foreground flex flex-col gap-1">
                  <li>
                    {t("dataSettings.countCategories", {
                      matched: count(preview.categories_matched),
                      added: count(preview.categories_new),
                    })}
                  </li>
                  <li>
                    {t("dataSettings.countMethods", {
                      matched: count(preview.methods_matched),
                      added: count(preview.methods_new),
                    })}
                  </li>
                  <li>{t("dataSettings.countSubs", { count: count(preview.subscriptions) })}</li>
                  <li>
                    {t("dataSettings.countPayments", {
                      charges: count(preview.charges),
                      refunds: count(preview.refunds),
                    })}
                  </li>
                </ul>
              </div>
              <div className="flex gap-2">
                <Button
                  disabled={doImport.isPending}
                  onClick={() => doImport.mutate(true)}
                >
                  {doImport.isPending ? t("dataSettings.importing") : t("dataSettings.confirm")}
                </Button>
                <Button
                  variant="outline"
                  disabled={doImport.isPending}
                  onClick={() => {
                    setPreview(null);
                    setPayload("");
                    setFileName("");
                    if (fileRef.current) fileRef.current.value = "";
                  }}
                >
                  {t("common.cancel")}
                </Button>
              </div>
            </div>
          )}
          <p className="text-muted-foreground text-xs">{t("dataSettings.importHint")}</p>
        </CardContent>
      </Card>
    </div>
  );
}

export const Component = DataSettingsPage;
