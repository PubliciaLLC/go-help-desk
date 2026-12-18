// The polite announcement of a create. Always rendered, even when empty: a live
// region has to be in the page before its text changes to be read out.
export function CreateStatus({ message }: { message: string }) {
  return (
    <div role="status" aria-live="polite" className="sr-only">
      {message}
    </div>
  )
}
