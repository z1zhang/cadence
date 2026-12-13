/**
 * The brand mark, shared by the sidebar and favicon.svg so the tab icon and
 * the in-app logo are the same artwork: a crescent moon (月) with three
 * shrinking dots (律, the beat).
 */
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 64 64" className={className} role="img" aria-label="月律" focusable="false">
      <rect width="64" height="64" rx="14" fill="#4f46e5" />
      <path d="M40 12a20 20 0 1 0 0 40 26 26 0 0 1 0-40z" fill="#ffffff" />
      <circle cx="46" cy="22" r="2.6" fill="#ffffff" opacity="0.9" />
      <circle cx="50" cy="32" r="2" fill="#ffffff" opacity="0.7" />
      <circle cx="46" cy="42" r="1.5" fill="#ffffff" opacity="0.5" />
    </svg>
  );
}
