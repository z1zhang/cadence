import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

/**
 * Read-only tag chips used in lists, cards and detail views.
 */
export function TagBadges({
  tags,
  className,
}: {
  tags?: string[] | null;
  className?: string;
}) {
  const { t } = useTranslation();
  if (!tags || tags.length === 0) return null;
  return (
    <span
      className={cn("flex flex-wrap gap-1", className)}
      aria-label={t("tags.label")}
    >
      {tags.map((tag) => (
        <Badge key={tag} variant="muted" className="font-normal">
          {tag}
        </Badge>
      ))}
    </span>
  );
}
