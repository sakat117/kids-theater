/**
 * Parse a raw tag string (comma, full-width comma, or ideographic comma separated)
 * into a sorted array of trimmed, non-empty strings.
 */
export function parseTags(raw: string): string[] {
  return raw
    .split(/[,，、]+/)
    .map(t => t.trim())
    .filter(t => t.length > 0);
}
