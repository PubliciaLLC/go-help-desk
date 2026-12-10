// What the editor says wherever an administrator decides whether a custom field
// is on the new-ticket form (1.3.0, H3; DESIGN, "Custom fields: the UI is the
// rule", the owner's words). A field kept off the form is not hidden: a requester
// reads every value their ticket holds.
export function FieldFormHint({ id }: { id: string }) {
  return (
    <p id={id} className="mt-1 text-xs text-fg-faint">
      Not showing a field on the form does not hide it: a value staff enter is shown to the requester on their
      ticket. Do not use custom fields for notes about the requester.
    </p>
  )
}
