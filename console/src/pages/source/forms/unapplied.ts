import { useEffect, useRef, useState } from 'react'

// Whether a form holds something typed into it and not yet applied. A form's
// fields live in the form, so taking it off the screen — a change of tab, a
// change of page — is what loses them; the page that guards leaving cannot
// know that from the text it holds, because a form writes the text only when
// it is applied.
//
// The values are compared as text against the ones the form opened with, so a
// value typed and taken back again is not a change.
export function useUnapplied(values: unknown): boolean {
  const shape = JSON.stringify(values)
  const [opened] = useState(shape)
  return shape !== opened
}

// Tells the page what a form is holding. A form with more than one place to
// type in answers for all of them at once, because the page keeps one answer
// per form and the last report wins.
export function useReportUnapplied(unapplied: boolean, report: (unapplied: boolean) => void) {
  // The report is called from an effect, which runs after the render that
  // changed the answer — and from the cleanup of a form that is closing,
  // which is the one the guard must not be left holding. It is held here so
  // that the closing form reports through whatever the page last passed.
  const latest = useRef(report)
  useEffect(() => {
    latest.current = report
  })
  useEffect(() => {
    latest.current(unapplied)
  }, [unapplied])
  useEffect(() => () => latest.current(false), [])
}
