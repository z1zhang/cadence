import { useState } from "react";
import { ChevronDownIcon } from "lucide-react";
import { useTranslation } from "react-i18next";

import type { DictionaryItem } from "@/lib/api-client";
import { dictionaryTree, type DictionaryNode } from "@/hooks/use-dictionary";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

/**
 * Multi-select category filter with checkboxes. Categories keep their
 * two-level shape: a parent checkbox selects the parent and all of its
 * children, and children can be picked individually. The selected ids are
 * handed back as-is (the API includes children of selected parents).
 */
export function CategoryFilter({
  categories,
  value,
  onChange,
  label,
}: {
  categories: DictionaryItem[];
  value: string[];
  onChange: (ids: string[]) => void;
  label: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const tree = dictionaryTree(categories);
  const names = new Map(categories.map((c) => [c.id, c.name]));
  const selected = new Set(value);

  const triggerText =
    value.length === 0
      ? t("categoryFilter.all")
      : value.length === 1
        ? (names.get(value[0]) ?? t("categoryFilter.all"))
        : t("categoryFilter.many", {
            name: names.get(value[0]) ?? "",
            count: value.length,
          });

  // A selected parent stands for itself plus all of its children, so the
  // stored ids stay minimal: selecting a parent only stores the parent, and
  // selecting every child collapses back to the parent.
  const childIdsOf = (node: DictionaryNode) => node.children.map((c) => c.id);
  const allChildrenSelected = (node: DictionaryNode) => {
    const children = childIdsOf(node);
    return children.length > 0 && children.every((id) => selected.has(id));
  };
  const parentChecked = (node: DictionaryNode) =>
    selected.has(node.id) || allChildrenSelected(node);
  const parentIndeterminate = (node: DictionaryNode) =>
    !parentChecked(node) && childIdsOf(node).some((id) => selected.has(id));

  const toggleParent = (node: DictionaryNode) => {
    const next = new Set(selected);
    const children = childIdsOf(node);
    if (parentChecked(node)) {
      next.delete(node.id);
      for (const id of children) next.delete(id);
    } else {
      next.add(node.id);
      for (const id of children) next.delete(id);
    }
    onChange([...next]);
  };

  const toggleChild = (node: DictionaryNode, childId: string) => {
    const next = new Set(selected);
    const children = childIdsOf(node);
    if (parentChecked(node)) {
      // Unchecking one child of a selected parent: expand the parent into
      // the remaining children so the parent stops meaning "all".
      if (next.has(node.id)) {
        next.delete(node.id);
        for (const id of children) if (id !== childId) next.add(id);
      } else {
        next.delete(childId);
      }
    } else if (next.has(childId)) {
      next.delete(childId);
    } else {
      next.add(childId);
    }
    if (children.length > 0 && children.every((id) => next.has(id))) {
      for (const id of children) next.delete(id);
      next.add(node.id);
    }
    onChange([...next]);
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="w-44 justify-between gap-2 font-normal"
          aria-label={label}
        >
          <span className="truncate">{triggerText}</span>
          <ChevronDownIcon className="size-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-2">
        <div className="flex items-center justify-between px-1 pb-1">
          <span className="text-muted-foreground text-xs">{t("categoryFilter.title")}</span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-6 px-2 text-xs"
            disabled={value.length === 0}
            onClick={() => onChange([])}
          >
            {t("categoryFilter.clear")}
          </Button>
        </div>
        <div className="flex max-h-72 flex-col gap-0.5 overflow-y-auto">
          {tree.map((node) => (
            <div key={node.id}>
              <div className="hover:bg-accent flex items-center gap-2 rounded px-2 py-1.5">
                <Checkbox
                  id={`cat-filter-${node.id}`}
                  checked={
                    parentChecked(node)
                      ? true
                      : parentIndeterminate(node)
                        ? "indeterminate"
                        : false
                  }
                  onCheckedChange={() => toggleParent(node)}
                />
                <label
                  htmlFor={`cat-filter-${node.id}`}
                  className="flex-1 cursor-pointer text-sm"
                >
                  {node.name}
                </label>
              </div>
              {node.children.map((child) => (
                <div
                  key={child.id}
                  className="hover:bg-accent flex items-center gap-2 rounded py-1.5 pr-2 pl-7"
                >
                  <Checkbox
                    id={`cat-filter-${child.id}`}
                    checked={parentChecked(node) || selected.has(child.id)}
                    onCheckedChange={() => toggleChild(node, child.id)}
                  />
                  <label
                    htmlFor={`cat-filter-${child.id}`}
                    className="flex-1 cursor-pointer text-sm"
                  >
                    {child.name}
                  </label>
                </div>
              ))}
            </div>
          ))}
          {tree.length === 0 ? (
            <p className="text-muted-foreground px-2 py-3 text-xs">—</p>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}
