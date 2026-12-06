import type { Paginated } from '../types'

export async function collectPages<T extends { id: string }>(
  read: (page: number, pageSize: number) => Promise<Paginated<T>>,
): Promise<T[]> {
  const first = await read(1, 100)
  const items = new Map(first.items.map((item) => [item.id, item]))
  for (let page = first.page + 1; (page - 1) * first.pageSize < first.total; page++) {
    const next = await read(page, first.pageSize)
    if (!next.items.length) break
    for (const item of next.items) items.set(item.id, item)
  }
  return [...items.values()]
}
