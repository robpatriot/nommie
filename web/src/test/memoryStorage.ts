/** A `Storage` held in memory, empty unless given entries. */
export function createMemoryStorage(
  entries: Record<string, string> = {},
): Storage {
  const items = new Map(Object.entries(entries));
  return {
    get length() {
      return items.size;
    },
    clear() {
      items.clear();
    },
    getItem: (key) => items.get(key) ?? null,
    key: (index) => [...items.keys()][index] ?? null,
    removeItem(key) {
      items.delete(key);
    },
    setItem(key, value) {
      items.set(key, value);
    },
  };
}

/** A `Storage` whose every read and write throws, as a blocked one does. */
export function createThrowingStorage(): Storage {
  const refuse = (): never => {
    throw new DOMException("The storage is blocked.", "SecurityError");
  };
  return {
    get length(): number {
      return refuse();
    },
    clear: refuse,
    getItem: refuse,
    key: refuse,
    removeItem: refuse,
    setItem: refuse,
  };
}
