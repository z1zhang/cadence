import { CategoryIcon } from "@/components/data-display/CategoryIcon";
import { cn } from "@/lib/utils";

/**
 * One logo slot for both subscriptions and equipment: the chosen image when
 * there is one, otherwise the category's icon. Both sit in the SAME fixed box
 * (the size comes from className) so rows and cards stay aligned whether an
 * item has an image or falls back to an icon.
 */
export function EntityIcon({
  src,
  categoryIcon,
  className,
}: {
  src?: string | null;
  categoryIcon?: string | null;
  className?: string;
}) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex shrink-0 items-center justify-center overflow-hidden rounded",
        className,
      )}
    >
      {src ? (
        <img src={src} alt="" className="size-full object-contain" />
      ) : (
        <CategoryIcon name={categoryIcon} className="text-muted-foreground size-[80%]" />
      )}
    </span>
  );
}
