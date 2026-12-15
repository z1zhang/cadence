import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CheckIcon, PlusIcon, TagsIcon, XIcon } from "lucide-react";

import { useDictionary } from "@/hooks/use-dictionary";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

/**
 * Multi-select tag field. Values are tag names (the API resolves or creates
 * unknown names), so a tag can be added here before it exists in the
 * dictionary.
 */
export function TagPicker({
  value,
  onChange,
  id,
  label,
}: {
  value: string[];
  onChange: (next: string[]) => void;
  id?: string;
  label?: string;
}) {
  const { t } = useTranslation();
  const { data: tags = [] } = useDictionary("tag");
  const [open, setOpen] = useState(false);
  const [input, setInput] = useState("");
  const selected = new Set(value);

  const add = (raw: string) => {
    const name = raw.trim();
    if (!name) return;
    if (!selected.has(name)) onChange([...value, name]);
    setInput("");
  };
  const toggle = (name: string) => {
    onChange(selected.has(name) ? value.filter((tag) => tag !== name) : [...value, name]);
  };
  const remove = (name: string) => onChange(value.filter((tag) => tag !== name));

  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label ?? t("tags.label")}</Label>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            id={id}
            type="button"
            variant="outline"
            className="h-auto min-h-9 w-full justify-between gap-2 whitespace-normal py-1.5 text-left font-normal"
            aria-label={label ?? t("tags.label")}
          >
            <span className="flex flex-wrap items-center gap-1.5">
              {value.length === 0 ? (
                <span className="text-muted-foreground">{t("tags.placeholder")}</span>
              ) : (
                value.map((tag) => (
                  <Badge key={tag} variant="muted" className="gap-1 font-normal">
                    {tag}
                    <span
                      role="button"
                      tabIndex={-1}
                      aria-label={t("tags.remove", { name: tag })}
                      className="hover:text-foreground cursor-pointer"
                      onClick={(event) => {
                        event.stopPropagation();
                        remove(tag);
                      }}
                    >
                      <XIcon className="size-3" />
                    </span>
                  </Badge>
                ))
              )}
            </span>
            <TagsIcon className="text-muted-foreground size-4 shrink-0" />
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-64 p-0">
          <div className="flex items-center gap-2 border-b p-2">
            <Input
              value={input}
              onChange={(event) => setInput(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  add(input);
                }
              }}
              placeholder={t("tags.addPlaceholder")}
              aria-label={t("tags.addPlaceholder")}
              maxLength={100}
              className="h-8"
            />
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t("tags.add")}
              onClick={() => add(input)}
            >
              <PlusIcon className="size-4" />
            </Button>
          </div>
          <div className="max-h-64 overflow-y-auto p-1">
            {tags.length === 0 ? (
              <p className="text-muted-foreground px-2 py-2 text-xs">{t("tags.empty")}</p>
            ) : (
              tags.map((tag) => (
                <button
                  key={tag.id}
                  type="button"
                  className="hover:bg-accent flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm"
                  onClick={() => toggle(tag.name)}
                >
                  <span
                    className={cn(
                      "border-input flex size-4 shrink-0 items-center justify-center rounded-[4px] border",
                      selected.has(tag.name) && "bg-primary text-primary-foreground",
                    )}
                  >
                    {selected.has(tag.name) ? <CheckIcon className="size-3.5" /> : null}
                  </span>
                  <span className="truncate">{tag.name}</span>
                </button>
              ))
            )}
          </div>
        </PopoverContent>
      </Popover>
    </div>
  );
}
