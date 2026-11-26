import { createContext } from 'react'

/**
 * The palette a board names. Its colours are custom properties set on the board itself; this is
 * only the name, so a chart knows the board changed its mind and has to read them again.
 *
 * Kept apart from the chart so a page can provide it without pulling the charting library in.
 */
export const BoardPalette = createContext<string>('default')
