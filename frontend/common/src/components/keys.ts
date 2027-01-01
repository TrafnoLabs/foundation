// The key held with a click or a letter for a command, as the person's computer names it
export const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
export const modifierKey = mac ? '⌘' : 'Ctrl'
