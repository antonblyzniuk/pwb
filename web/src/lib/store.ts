import { useLayoutEffect, useState } from "preact/hooks";

/** State that several components share. A component that calls the hook renders again on a change. */
export function create<T extends object>(init: (set: (change: Partial<T>) => void) => T) {
  const listeners = new Set<(state: T) => void>();
  let state = init((change) => {
    state = { ...state, ...change };
    for (const listener of [...listeners]) listener(state);
  });

  function useStore(): T {
    const [shown, show] = useState(state);
    useLayoutEffect(() => {
      show(state); // it may have changed since the first render
      listeners.add(show);
      return () => void listeners.delete(show);
    }, []);
    return shown;
  }
  return Object.assign(useStore, { getState: () => state });
}
