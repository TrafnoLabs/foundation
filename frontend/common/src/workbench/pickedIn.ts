// The words selected inside an element, or none when the selection is
// elsewhere or reaches out of it.
export function pickedIn(box: HTMLElement | null): string {
  const s = window.getSelection()
  if (!box || !s || s.isCollapsed || !box.contains(s.anchorNode) || !box.contains(s.focusNode)) return ''
  return s.toString().trim()
}
