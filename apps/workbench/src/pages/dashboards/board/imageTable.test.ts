import { expect, it } from 'vitest'
import { fitImageTable } from './imageTable'

function image(markup: string, width: number, sizes: number[]) {
  const host = document.createElement('div')
  host.innerHTML = '<table>' + markup + '</table>'
  const table = host.querySelector('table')!
  Object.defineProperties(host, {
    clientWidth: { value: width },
    scrollWidth: { value: sizes.reduce((total, size) => total + size, 0) },
  })
  for (const cell of table.tBodies[0].rows[0].cells) {
    cell.getBoundingClientRect = () => new DOMRect(0, 0, sizes[cell.cellIndex], 24)
  }
  fitImageTable(table)
  return [...host.querySelectorAll('table')]
}

it('keeps row identifiers, totals and comparison labels when splitting a wide table', () => {
  const tables = image(`
    <thead><tr><th>#</th><th>Shop</th><th>Sales</th><th data-metric="Sales">YoY</th><th>Orders</th></tr></thead>
    <tbody><tr><th class="wb-chart-index">1</th><td>A</td><td>100</td><td>+3%</td><td>20</td></tr></tbody>
    <tfoot><tr><th></th><th>Sum</th><td>100</td><td></td><td>20</td></tr></tfoot>
  `, 180, [20, 65, 60, 45, 50])
  expect(tables).toHaveLength(2)
  const cells = (table: HTMLTableElement) => [...table.rows].map((row) => [...row.cells].map((cell) => cell.textContent))
  expect(cells(tables[0])).toEqual([['#', 'Shop', 'Sales'], ['1', 'A', '100'], ['', 'Sum', '100']])
  expect(cells(tables[1])).toEqual([['#', 'Shop', 'Sales · YoY', 'Orders'], ['1', 'A', '+3%', '20'], ['', 'Sum', '', '20']])
})

it('splits a two-level pivot across its column groups without losing values', () => {
  const tables = image(`
    <thead>
      <tr><th rowspan="2">Shop</th><th colspan="2">June</th><th colspan="2">July</th></tr>
      <tr><th>Sales</th><th>Tax</th><th>Sales</th><th>Tax</th></tr>
    </thead>
    <tbody><tr><th>A</th><td>150</td><td>15</td><td>100</td><td>10</td></tr></tbody>
  `, 190, [40, 50, 50, 50, 50])
  expect(tables).toHaveLength(2)
  expect(tables[0].rows[0].cells[1].colSpan).toBe(2)
  expect(tables[0].rows[0].cells[2].colSpan).toBe(1)
  expect(tables[1].rows[0].cells[0].rowSpan).toBe(2)
  expect(tables[1].rows[0].cells[1].textContent).toBe('July')
  expect(tables[1].rows[1].textContent).toBe('Tax')
  expect([...tables[1].rows[2].cells].map((cell) => cell.textContent)).toEqual(['A', '10'])
})

it('keeps a table that already fits in one piece', () => {
  const tables = image('<tbody><tr><th>Q1</th><td>200</td><td>123</td></tr></tbody>', 300, [100, 100, 100])
  expect(tables).toHaveLength(1)
  expect(tables[0].rows[0].cells).toHaveLength(3)
})
