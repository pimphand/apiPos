export function recordsWithId<T extends { id: string }>(value: unknown): T[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is T =>
    item !== null && typeof item === 'object' && typeof item.id === 'string' && item.id.length > 0
  );
}
