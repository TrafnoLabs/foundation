import { createContext, useContext } from 'react'

/**
 * Set for the one thing in a grid's place (forge 099-138): a card there is as
 * tall as its row, so a row of cards ends at one line. A box with one child
 * passes it on; anything else that holds things clears it.
 */
export const PlaceContext = createContext(false)

export const useInPlace = () => useContext(PlaceContext)
