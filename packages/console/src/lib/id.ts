/**
 * Eight characters of base 62: about 47 bits, or one in 2.2·10¹⁴.
 *
 * No clock in it and no counter. A counter buys uniqueness within one page and spends entropy, which
 * is the wrong trade for a label that many pages mint at once — two tabs minting in the same
 * millisecond should not be able to collide by arithmetic. `Math.random` is not a security source;
 * an id here names a message or a visit, and the server decides what anyone may do with it.
 */
const ALPHABET = '0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ'

// 62⁸ = 2.18·10¹⁴, under the largest integer a double holds exactly, so one draw covers the width.
const SPACE = 62 ** 8

export function newID(): string {
  let rest = Math.floor(Math.random() * SPACE)
  let out = ''
  for (let i = 0; i < 8; i += 1) {
    out = ALPHABET[rest % 62] + out
    rest = Math.floor(rest / 62)
  }
  return out
}
