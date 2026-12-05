/**
 * The options of a factor change, or no argument at all when no box is
 * ticked. A call that asks for nothing is then the call it always was, and
 * every flag is absent rather than false.
 */
export function flagArgs<T extends Record<string, boolean>>(flags: T): [] | [T] {
  return Object.values(flags).some(Boolean) ? [flags] : []
}
