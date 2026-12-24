type Part = string | false | null | undefined | Part[];

/** Class names in a row, without the parts that don't apply. */
export function clsx(...parts: Part[]): string {
  return parts
    .map((part) => (Array.isArray(part) ? clsx(...part) : part))
    .filter(Boolean)
    .join(" ");
}
